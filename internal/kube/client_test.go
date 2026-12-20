package kube

import (
	"context"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A real TLS/HTTP exchange over net.Pipe keeps the fixture independent of host networking.
type pipeListener struct {
	accept chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case conn := <-l.accept:
		return conn, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *pipeListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (l *pipeListener) Addr() net.Addr {
	return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 443}
}

func (l *pipeListener) dial(ctx context.Context, _, address string) (net.Conn, error) {
	if address != l.Addr().String() {
		return nil, fmt.Errorf("unexpected test destination: %s", address)
	}
	client, server := net.Pipe()
	select {
	case l.accept <- server:
		return client, nil
	case <-ctx.Done():
		client.Close()
		server.Close()
		return nil, ctx.Err()
	case <-l.closed:
		client.Close()
		server.Close()
		return nil, net.ErrClosed
	}
}

type fixtureServer struct {
	*httptest.Server
	listener *pipeListener
}

func newFixtureServer(handler http.Handler) fixtureServer {
	listener := &pipeListener{accept: make(chan net.Conn), closed: make(chan struct{})}
	server := &httptest.Server{Listener: listener, Config: &http.Server{Handler: handler}}
	server.StartTLS()
	return fixtureServer{Server: server, listener: listener}
}

func kubeconfig(t *testing.T, server fixtureServer, auth, clusterFields string) string {
	t.Helper()
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	content := fmt.Sprintf(`apiVersion: v1
kind: Config
current-context: default-context
contexts:
- name: default-context
  context: {cluster: unused, user: fixture}
- name: explicit
  context: {cluster: selected, user: fixture}
clusters:
- name: unused
  cluster: {server: 'https://localhost:1'}
- name: selected
  cluster:
    server: %s
    certificate-authority-data: %s
%susers:
- name: fixture
  user:
%s`, server.URL, base64.StdEncoding.EncodeToString(cert), clusterFields, auth)
	path := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReadOnlyScopeAndPagination(t *testing.T) {
	var requests atomic.Int32
	server := newFixtureServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodGet || req.URL.Path != "/api/v1/namespaces/testing/pods" ||
			req.URL.Query().Get("limit") != "100" || req.Header.Get("Authorization") != "Bearer synthetic" ||
			req.ContentLength != 0 {
			t.Errorf("unexpected request: %s %s", req.Method, req.URL)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch count := requests.Add(1); count {
		case 1:
			fmt.Fprint(w, `{"metadata":{"continue":"cursor+/="},"items":[{"metadata":{"name":"pod","namespace":"testing"},"spec":{"containers":[{"env":[{"name":"PASSWORD","value":"ignored"}]}]}}]}`)
		case 2:
			if req.URL.Query().Get("continue") != "cursor+/=" {
				t.Error("continuation token was not preserved")
			}
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, "private Kubernetes error details")
		default:
			t.Error("unexpected API request")
		}
	}))
	defer server.Close()
	client, err := newClient(kubeconfig(t, server, "    token: synthetic\n", ""), "explicit", server.listener.dial)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result := client.Pods(ctx, "testing")
	if result.State != PermissionDenied || len(result.Items) != 1 || requests.Load() != 2 ||
		strings.Contains(fmt.Sprintf("%+v", result), "private Kubernetes error") ||
		strings.Contains(fmt.Sprintf("%+v", result), "PASSWORD") {
		t.Fatalf("unexpected results: %+v", result)
	}
	if result := client.Pods(ctx, "../secrets"); result.State != Incomplete || requests.Load() != 2 {
		t.Fatalf("invalid namespace reached API: %+v", result)
	}
}

func TestRejectUnsafeKubeconfig(t *testing.T) {
	server := newFixtureServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("invalid kubeconfig reached the server")
	}))
	defer server.Close()
	for _, tt := range []struct {
		name, context, user, cluster string
	}{
		{"explicit context required", "", "    token: synthetic\n", ""},
		{"missing context", "missing", "    token: synthetic\n", ""},
		{"exec", "explicit", "    exec: {command: never-run, apiVersion: client.authentication.k8s.io/v1}\n", ""},
		{"auth provider", "explicit", "    auth-provider: {name: never-run}\n", ""},
		{"impersonation", "explicit", "    as: unauthorized\n", ""},
		{"unverified TLS", "explicit", "    token: synthetic\n", "    insecure-skip-tls-verify: true\n"},
		{"proxy", "explicit", "    token: synthetic\n", "    proxy-url: https://localhost:1\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := newClient(kubeconfig(t, server, tt.user, tt.cluster), tt.context, server.listener.dial); err == nil {
				t.Fatal("unsafe configuration was accepted")
			}
		})
	}
}

func TestPaginationAndResponseFailures(t *testing.T) {
	for _, tt := range []struct {
		name     string
		status   int
		body     string
		expected State
	}{
		{"missing API", http.StatusNotFound, "", Unsupported},
		{"redirect", http.StatusTemporaryRedirect, "", Incomplete},
		{"malformed", http.StatusOK, `{"items":`, Incomplete},
		{"trailing JSON", http.StatusOK, `{"items":[]}{}`, Incomplete},
		{"missing items", http.StatusOK, `{}`, Incomplete},
		{"oversized", http.StatusOK, `{"items":[]}` + strings.Repeat(" ", maxBody), Incomplete},
		{"repeated cursor", http.StatusOK, `{"metadata":{"continue":"same"},"items":[]}`, Incomplete},
		{"empty valid list", http.StatusOK, `{"items":[]}`, Complete},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := newFixtureServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.URL.Path != "/api/v1/namespaces/testing/pods" {
					t.Error("redirect was followed")
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				w.Header().Set("Location", "/api/v1/namespaces/testing/secrets")
				w.WriteHeader(tt.status)
				fmt.Fprint(w, tt.body)
			}))
			defer server.Close()
			client, err := newClient(kubeconfig(t, server, "    token: synthetic\n", ""), "explicit", server.listener.dial)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if got := client.Pods(ctx, "testing"); got.State != tt.expected {
				t.Fatalf("expected %s, got %+v", tt.expected, got)
			}
		})
	}
}

func TestCancellation(t *testing.T) {
	server := newFixtureServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		<-req.Context().Done()
	}))
	defer server.Close()
	client, err := newClient(kubeconfig(t, server, "    token: synthetic\n", ""), "explicit", server.listener.dial)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if got := client.Pods(ctx, "testing"); got.State != Incomplete || got.Note != "collection canceled or timed out" {
		t.Fatalf("unexpected timeout result: %+v", got)
	}
}

func TestUntrustedTLSNeverReceivesCredentials(t *testing.T) {
	server := newFixtureServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("untrusted API server received a request")
	}))
	defer server.Close()
	path := kubeconfig(t, server, "    token: synthetic\n", "")
	config, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for line := range strings.SplitSeq(string(config), "\n") {
		if !strings.Contains(line, "certificate-authority-data:") {
			lines = append(lines, line)
		}
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	client, err := newClient(path, "explicit", server.listener.dial)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if result := client.Pods(ctx, "testing"); result.State != Incomplete || len(result.Items) != 0 ||
		result.Note != "Kubernetes API request failed" {
		t.Fatalf("unexpected result for untrusted TLS: %+v", result)
	}
}

func TestCanceledNamespaceDoesNotDial(t *testing.T) {
	server := newFixtureServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("canceled collection reached the fixture")
	}))
	defer server.Close()
	client, err := newClient(kubeconfig(t, server, "    token: synthetic\n", ""), "explicit",
		func(context.Context, string, string) (net.Conn, error) {
			t.Error("canceled collection tried to dial")
			return nil, context.Canceled
		})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result := client.ReadNamespace(ctx, Scope{Namespace: "testing", DNSNamespace: "dns-testing", Cluster: true})
	if result.Pods.State != Incomplete || result.Network.DNS.State != Incomplete || result.Infrastructure.Nodes.State != Incomplete {
		t.Fatalf("cancellation did not reach all scopes: %+v", result)
	}
}

func TestPaginationStopsAtBound(t *testing.T) {
	var requests atomic.Int32
	server := newFixtureServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		n := requests.Add(1)
		if n > maxPages {
			t.Error("pagination exceeded its hard cap")
		}
		fmt.Fprintf(w, `{"metadata":{"continue":"page-%d"},"items":[{"metadata":{"name":"pod-%d","namespace":"testing"}}]}`, n, n)
	}))
	defer server.Close()
	client, err := newClient(kubeconfig(t, server, "    token: synthetic\n", ""), "explicit", server.listener.dial)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	result := client.Pods(ctx, "testing")
	if result.State != Incomplete || result.Note != "pagination limit reached" ||
		len(result.Items) != maxPages || int(requests.Load()) != maxPages {
		t.Fatalf("pagination cap did not retain collected pages: %+v", result)
	}
}

func TestNamespaceRoutes(t *testing.T) {
	t.Run("namespace only", func(t *testing.T) { testNamespaceRoutes(t, false) })
	t.Run("explicit cluster", func(t *testing.T) { testNamespaceRoutes(t, true) })
}

func testNamespaceRoutes(t *testing.T, cluster bool) {
	expected := []string{
		"/api/v1/namespaces/testing/pods",
		"/api/v1/namespaces/testing/events",
		"/apis/batch/v1/namespaces/testing/jobs",
		"/apis/apps/v1/namespaces/testing/deployments",
		"/apis/apps/v1/namespaces/testing/statefulsets",
		"/apis/apps/v1/namespaces/testing/daemonsets",
		"/apis/apps/v1/namespaces/testing/replicasets",
		"/api/v1/namespaces/testing/services",
		"/apis/discovery.k8s.io/v1/namespaces/testing/endpointslices",
		"/apis/networking.k8s.io/v1/namespaces/testing/ingresses",
		"/apis/networking.k8s.io/v1/namespaces/testing/networkpolicies",
		"/apis/apps/v1/namespaces/dns-testing/deployments",
		"/api/v1/namespaces/testing/persistentvolumeclaims",
	}
	if cluster {
		expected = append(expected, "/api/v1/persistentvolumes", "/apis/storage.k8s.io/v1/storageclasses", "/api/v1/nodes")
	}
	var requestNumber atomic.Int32
	server := newFixtureServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		i := int(requestNumber.Add(1)) - 1
		if i >= len(expected) || req.Method != http.MethodGet || req.URL.Path != expected[i] || req.ContentLength != 0 {
			t.Errorf("unexpected route: %s %s", req.Method, req.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if strings.HasSuffix(req.URL.Path, "/statefulsets") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if strings.Contains(req.URL.Path, "/namespaces/dns-testing/") && req.URL.Query().Get("fieldSelector") != "metadata.name=coredns" {
			t.Errorf("unexpected CoreDNS selector: %s", req.URL.RawQuery)
		}
		fmt.Fprint(w, `{"items":[]}`)
	}))
	defer server.Close()
	client, err := newClient(kubeconfig(t, server, "    token: synthetic\n", ""), "explicit", server.listener.dial)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	data := client.ReadNamespace(ctx, Scope{Namespace: "testing", DNSNamespace: "dns-testing", Cluster: cluster})
	if int(requestNumber.Load()) != len(expected) || data.Pods.State != Complete || data.Events.State != Complete ||
		data.Jobs.State != Complete || data.Deployments.State != Complete ||
		data.StatefulSets.State != PermissionDenied || data.DaemonSets.State != Complete || data.Network.DNS.State != Complete {
		t.Fatalf("unexpected collection: %+v", data)
	}
	want := Skipped
	if cluster {
		want = Complete
	}
	if data.Infrastructure.Claims.State != Complete || data.Infrastructure.Volumes.State != want ||
		data.Infrastructure.StorageClasses.State != want || data.Infrastructure.Nodes.State != want {
		t.Fatalf("unexpected storage and node coverage: %+v", data.Infrastructure)
	}
}
