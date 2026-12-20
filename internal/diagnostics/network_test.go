package diagnostics

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/techie-ASK/kuberoottrace/internal/kube"
)

func fixtureList[T any](t *testing.T, input string) kube.Collection[T] {
	t.Helper()
	var items []T
	if err := json.Unmarshal([]byte(input), &items); err != nil {
		t.Fatal(err)
	}
	return kube.Collection[T]{State: kube.Complete, Items: items}
}

func TestNetworkDiagnostics(t *testing.T) {
	input := kube.NamespaceData{
		Pods: fixtureList[kube.Pod](t, `[
			{"metadata":{"name":"app","namespace":"test","labels":{"app":"api"}},"spec":{
				"containers":[{"name":"web","ports":[{"name":"http","protocol":"TCP"}]}],
				"initContainers":[{"name":"setup","ports":[{"name":"admin"}]}]
			}}
		]`),
		Network: kube.NetworkData{
			Services: fixtureList[kube.Service](t, `[
				{"metadata":{"name":"web","namespace":"test"},"spec":{"selector":{"app":"api"},"ports":[{"name":"web","port":80,"targetPort":"http"}]}},
				{"metadata":{"name":"admin","namespace":"test"},"spec":{"selector":{"app":"api"},"ports":[{"name":"admin","port":81,"targetPort":"admin"}]}},
				{"metadata":{"name":"mismatch","namespace":"test"},"spec":{"selector":{"app":"absent"},"ports":[{"port":82,"targetPort":8282}]}},
				{"metadata":{"name":"alias","namespace":"test"},"spec":{"type":"ExternalName"}}
			]`),
			Slices: fixtureList[kube.EndpointSlice](t, `[
				{"metadata":{"name":"web-a","namespace":"test","labels":{"kubernetes.io/service-name":"web"}},"ports":[{"name":"web","port":8080}],"endpoints":[{"conditions":{}}]},
				{"metadata":{"name":"bad-port","namespace":"test","labels":{"kubernetes.io/service-name":"mismatch"}},"ports":[{"port":9000}],"endpoints":[{"conditions":{"ready":true,"terminating":true}}]},
				{"metadata":{"name":"orphan","namespace":"test","labels":{"kubernetes.io/service-name":"missing"}},"ports":[]}
			]`),
			Ingresses: fixtureList[kube.Ingress](t, `[
				{"metadata":{"name":"router","namespace":"test"},"spec":{
					"defaultBackend":{"service":{"name":"gone","port":{"number":80}}},
					"rules":[{"http":{"paths":[{"backend":{"service":{"name":"web","port":{"name":"wrong"}}}}]}}]
				}}
			]`),
			Policies: fixtureList[kube.NetworkPolicy](t, `[
				{"metadata":{"name":"policy","namespace":"test"},"spec":{"policyTypes":["Ingress","Egress"],"ingress":[],"egress":[]}}
			]`),
			DNSNamespace: "platform",
			DNS: fixtureList[kube.Controller](t, `[
				{"metadata":{"namespace":"platform","name":"coredns","generation":1},"spec":{"replicas":2},"status":{"availableReplicas":1,"observedGeneration":1}}
			]`),
		},
	}
	result := EvaluateNamespace("test", input)
	var got []string
	for _, finding := range result.Findings {
		if finding.Evidence == "" {
			t.Fatalf("empty evidence: %+v", finding)
		}
		got = append(got, finding.RuleID+"/"+finding.Resource.Name)
	}
	want := []string{
		"dns.coredns-replicas/coredns", "endpointslice.service-consistency/bad-port", "endpointslice.service-consistency/orphan",
		"ingress.backend-port/router", "ingress.missing-service/router",
		"networkpolicy.empty-egress/policy", "networkpolicy.empty-ingress/policy",
		"service.no-ready-endpoint/admin", "service.target-port/admin",
		"service.no-ready-endpoint/mismatch", "service.selector-mismatch/mismatch",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("expected %v, got %v", want, got)
	}
}

func TestNetworkIncompleteRelationships(t *testing.T) {
	input := kube.NamespaceData{
		Pods: kube.Collection[kube.Pod]{State: kube.PermissionDenied, Note: "synthetic access denial"},
		Network: kube.NetworkData{
			Services: fixtureList[kube.Service](t, `[{"metadata":{"namespace":"test","name":"web"},"spec":{"selector":{"app":"web"}}}]`),
			Slices:   kube.Collection[kube.EndpointSlice]{State: kube.Unsupported},
			DNS:      kube.Collection[kube.Controller]{State: kube.Complete},
		},
	}
	result := EvaluateNamespace("test", input)
	if len(result.Findings) != 0 {
		t.Fatalf("incomplete inputs generated findings: %+v", result.Findings)
	}
	for _, check := range result.Checks {
		switch check.RuleID {
		case "service.selector-mismatch":
			if check.Status != "permission-denied" {
				t.Fatalf("unexpected selector coverage: %+v", check)
			}
		case "service.no-ready-endpoint", "dns.coredns-replicas":
			if check.Status != "unsupported" {
				t.Fatalf("unexpected coverage: %+v", check)
			}
		}
	}
}
