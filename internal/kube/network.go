package kube

import (
	"context"
	"net/url"

	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/apimachinery/pkg/util/validation"
)

type NetworkData struct {
	Services     Collection[Service]
	Slices       Collection[EndpointSlice]
	Ingresses    Collection[Ingress]
	Policies     Collection[NetworkPolicy]
	DNS          Collection[Controller]
	DNSNamespace string
}

func SkippedNetwork() NetworkData {
	return NetworkData{
		Services: Collection[Service]{State: Skipped}, Slices: Collection[EndpointSlice]{State: Skipped},
		Ingresses: Collection[Ingress]{State: Skipped}, Policies: Collection[NetworkPolicy]{State: Skipped},
		DNS: Collection[Controller]{State: Skipped},
	}
}

type Service struct {
	Metadata Metadata `json:"metadata"`
	Spec     struct {
		Type     string            `json:"type"`
		Selector map[string]string `json:"selector"`
		Ports    []ServicePort     `json:"ports"`
	} `json:"spec"`
}

type ServicePort struct {
	Name       string             `json:"name"`
	Protocol   string             `json:"protocol"`
	Port       int32              `json:"port"`
	TargetPort intstr.IntOrString `json:"targetPort"`
}

type EndpointSlice struct {
	Metadata struct {
		Metadata
		Labels struct {
			Service string `json:"kubernetes.io/service-name"`
		} `json:"labels"`
	} `json:"metadata"`
	Ports     []EndpointPort `json:"ports"`
	Endpoints []Endpoint     `json:"endpoints"`
}

type EndpointPort struct {
	Name     *string `json:"name"`
	Protocol *string `json:"protocol"`
	Port     *int32  `json:"port"`
}

type Endpoint struct {
	Conditions struct {
		Ready       *bool `json:"ready"`
		Terminating *bool `json:"terminating"`
	} `json:"conditions"`
	Target *struct {
		Kind      string `json:"kind"`
		Namespace string `json:"namespace"`
		Name      string `json:"name"`
		UID       string `json:"uid"`
	} `json:"targetRef"`
}

type Ingress struct {
	Metadata Metadata `json:"metadata"`
	Spec     struct {
		DefaultBackend IngressBackend `json:"defaultBackend"`
		Rules          []struct {
			HTTP *struct {
				Paths []struct {
					Backend IngressBackend `json:"backend"`
				} `json:"paths"`
			} `json:"http"`
		} `json:"rules"`
	} `json:"spec"`
}

type IngressBackend struct {
	Service *struct {
		Name string `json:"name"`
		Port struct {
			Name   string `json:"name"`
			Number int32  `json:"number"`
		} `json:"port"`
	} `json:"service"`
}

func (i Ingress) ServiceBackends() []IngressBackend {
	backends := []IngressBackend{i.Spec.DefaultBackend}
	for _, rule := range i.Spec.Rules {
		if rule.HTTP != nil {
			for _, path := range rule.HTTP.Paths {
				backends = append(backends, path.Backend)
			}
		}
	}
	return backends
}

type NetworkPolicy struct {
	Metadata Metadata `json:"metadata"`
	Spec     struct {
		PolicyTypes []string   `json:"policyTypes"`
		Ingress     []struct{} `json:"ingress"`
		Egress      []struct{} `json:"egress"`
	} `json:"spec"`
}

func (c *Client) readNetwork(ctx context.Context, scope, dnsNamespace string) NetworkData {
	data := NetworkData{
		Services:  list[Service](ctx, c, "/api/v1"+scope+"/services"),
		Slices:    list[EndpointSlice](ctx, c, "/apis/discovery.k8s.io/v1"+scope+"/endpointslices"),
		Ingresses: list[Ingress](ctx, c, "/apis/networking.k8s.io/v1"+scope+"/ingresses"),
		Policies:  list[NetworkPolicy](ctx, c, "/apis/networking.k8s.io/v1"+scope+"/networkpolicies"),
		DNS:       Collection[Controller]{State: Skipped, Note: "set --dns-namespace to inspect CoreDNS"},
	}
	if dnsNamespace == "" {
		return data
	}
	if len(validation.IsDNS1123Label(dnsNamespace)) != 0 {
		data.DNS = Collection[Controller]{State: Incomplete, Note: "invalid DNS namespace"}
		return data
	}
	data.DNSNamespace = dnsNamespace
	data.DNS = listWithQuery[Controller](ctx, c, "/apis/apps/v1/namespaces/"+dnsNamespace+"/deployments",
		url.Values{"fieldSelector": {"metadata.name=coredns"}})
	return data
}
