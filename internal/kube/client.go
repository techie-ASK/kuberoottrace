package kube

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

const (
	pageLimit = 100
	maxPages  = 100
	maxBody   = 4 << 20
)

type Client struct {
	server url.URL
	http   *http.Client
}

func NewClient(path, contextName string) (*Client, error) {
	return newClient(path, contextName, nil)
}

func newClient(path, contextName string, dial func(context.Context, string, string) (net.Conn, error)) (*Client, error) {
	loader := clientcmd.NewDefaultClientConfigLoadingRules()
	loader.ExplicitPath = path
	loader.MigrationRules = nil
	loader.WarnIfAllMissing = false
	config, err := loader.Load()
	if err != nil {
		return nil, errors.New("could not load kubeconfig")
	}
	selected := config.Contexts[contextName]
	if contextName == "" || selected == nil {
		return nil, errors.New("the requested context does not exist in kubeconfig")
	}
	cluster := config.Clusters[selected.Cluster]
	if cluster == nil || cluster.InsecureSkipTLSVerify || cluster.ProxyURL != "" {
		return nil, errors.New("the selected context requires a cluster with TLS verification and no configured proxy")
	}
	if user := config.AuthInfos[selected.AuthInfo]; user != nil {
		if user.Exec != nil || user.AuthProvider != nil || user.Impersonate != "" ||
			user.ImpersonateUID != "" || len(user.ImpersonateGroups) != 0 || len(user.ImpersonateUserExtra) != 0 {
			return nil, errors.New("credential plugins and impersonation are disabled")
		}
	}
	server, err := url.Parse(cluster.Server)
	if err != nil || server.Scheme != "https" || server.Hostname() == "" ||
		server.User != nil || server.RawQuery != "" || server.ForceQuery || server.Fragment != "" {
		return nil, errors.New("the selected cluster must have a valid HTTPS API server URL")
	}
	// Direct configuration keeps selection independent of current-context and in-cluster credentials.
	direct := clientcmd.NewNonInteractiveClientConfig(*config, contextName,
		&clientcmd.ConfigOverrides{CurrentContext: contextName}, nil)
	settings, err := direct.ClientConfig()
	if err != nil {
		return nil, errors.New("could not configure the selected Kubernetes context")
	}
	settings.Proxy = func(*http.Request) (*url.URL, error) { return nil, nil }
	settings.Dial = dial
	settings.UserAgent = "kuberoottrace"
	httpClient, err := rest.HTTPClientFor(settings)
	if err != nil {
		return nil, errors.New("could not initialize the Kubernetes HTTPS client")
	}
	client := *httpClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{server: *server, http: &client}, nil
}

func (c *Client) Pods(ctx context.Context, namespace string) Collection[Pod] {
	if len(validation.IsDNS1123Label(namespace)) != 0 {
		return Collection[Pod]{State: Incomplete, Note: "invalid namespace"}
	}
	return list[Pod](ctx, c, "/api/v1/namespaces/"+namespace+"/pods")
}

type page[T any] struct {
	Metadata struct {
		Continue string `json:"continue"`
	} `json:"metadata"`
	Items []T `json:"items"`
}

// Callers supply fixed API paths and validated namespace labels.
func list[T any](ctx context.Context, c *Client, path string) Collection[T] {
	return listWithQuery[T](ctx, c, path, make(url.Values))
}

func listWithQuery[T any](ctx context.Context, c *Client, path string, query url.Values) Collection[T] {
	result := Collection[T]{State: Complete}
	endpoint := c.server
	endpoint.Path = strings.TrimRight(endpoint.Path, "/") + path
	endpoint.RawPath = ""
	query.Set("limit", strconv.Itoa(pageLimit))
	seen := make(map[string]bool)
	for range maxPages {
		endpoint.RawQuery = query.Encode()
		next, state, note := getPage[T](ctx, c.http, &endpoint)
		if state != Complete {
			result.State, result.Note = state, note
			return result
		}
		result.Items = append(result.Items, next.Items...)
		token := next.Metadata.Continue
		if token == "" {
			return result
		}
		if len(token) > 8192 || seen[token] {
			result.State, result.Note = Incomplete, "invalid pagination token"
			return result
		}
		seen[token] = true
		query.Set("continue", token)
	}
	result.State, result.Note = Incomplete, "pagination limit reached"
	return result
}

func getPage[T any](ctx context.Context, client *http.Client, endpoint *url.URL) (page[T], State, string) {
	var result page[T]
	const canceled = "collection canceled or timed out"
	if ctx.Err() != nil {
		return result, Incomplete, canceled
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return result, Incomplete, "could not construct Kubernetes request"
	}
	request.Header.Set("Accept", "application/json")
	response, err := client.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return result, Incomplete, canceled
		}
		return result, Incomplete, "Kubernetes API request failed"
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return result, PermissionDenied, "Kubernetes API denied access"
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		return result, Unsupported, "Kubernetes API resource is unavailable"
	default:
		return result, Incomplete, "Kubernetes API returned an unexpected status"
	}
	body := &io.LimitedReader{R: response.Body, N: maxBody + 1}
	decoder := json.NewDecoder(body)
	if decoder.Decode(&result) != nil || decoder.Decode(new(json.RawMessage)) != io.EOF ||
		body.N == 0 || result.Items == nil || len(result.Items) > pageLimit {
		if ctx.Err() != nil {
			return result, Incomplete, canceled
		}
		return result, Incomplete, "invalid or oversized Kubernetes API response"
	}
	return result, Complete, ""
}
