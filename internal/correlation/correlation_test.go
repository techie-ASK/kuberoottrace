package correlation

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"github.com/techie-ASK/kuberoottrace/internal/diagnostics"
	"github.com/techie-ASK/kuberoottrace/internal/kube"
)

func fixture[T any](t *testing.T, text string) kube.Collection[T] {
	t.Helper()
	var items []T
	if err := json.Unmarshal([]byte(text), &items); err != nil {
		t.Fatal(err)
	}
	return kube.Collection[T]{Items: items, State: kube.Complete}
}

func TestCorrelateObservedRelationships(t *testing.T) {
	const namespace = "test"
	data := kube.NamespaceData{
		Pods: fixture[kube.Pod](t, `[
			{"metadata":{"name":"api","namespace":"test","uid":"pod-now","labels":{"app":"api"},"ownerReferences":[{"kind":"ReplicaSet","name":"api-rs","uid":"rs-now","controller":true}]},"spec":{"nodeName":"node","volumes":[{"persistentVolumeClaim":{"claimName":"claim"}}]}},
			{"metadata":{"name":"stale","namespace":"test","uid":"pod-stale-now","ownerReferences":[{"kind":"ReplicaSet","name":"api-rs","uid":"rs-old","controller":true}]}}
		]`),
		ReplicaSets: fixture[kube.ReplicaSet](t, `[
			{"metadata":{"name":"api-rs","namespace":"test","uid":"rs-now","ownerReferences":[{"kind":"Deployment","name":"api-deploy","uid":"deploy-now","controller":true}]}}
		]`),
		Deployments: fixture[kube.Controller](t, `[{"metadata":{"name":"api-deploy","namespace":"test","uid":"deploy-now"}}]`),
		Network: kube.NetworkData{
			Services: fixture[kube.Service](t, `[
				{"metadata":{"name":"by-selector","namespace":"test"},"spec":{"selector":{"app":"api"}}},
				{"metadata":{"name":"by-endpoint","namespace":"test"}}
			]`),
			Slices: fixture[kube.EndpointSlice](t, `[
				{"metadata":{"name":"a","namespace":"test","labels":{"kubernetes.io/service-name":"by-endpoint"}},"endpoints":[
					{"targetRef":{"kind":"Pod","namespace":"test","name":"api","uid":"pod-now"}},
					{"targetRef":{"kind":"Pod","namespace":"test","name":"stale","uid":"pod-stale-old"}}
				]}
			]`),
		},
		Infrastructure: kube.InfrastructureData{
			Claims:  fixture[kube.Claim](t, `[{"metadata":{"name":"claim","namespace":"test"},"spec":{"volumeName":"volume"}}]`),
			Volumes: fixture[kube.Volume](t, `[{"metadata":{"name":"volume"}}]`),
		},
	}
	newFinding := func(rule, kind, name string) diagnostics.Finding {
		return diagnostics.Finding{RuleID: rule, Resource: diagnostics.Resource{Kind: kind, Name: name, Namespace: namespace},
			Subject: "subject", Evidence: "synthetic " + rule, Recommendation: "Review observed evidence"}
	}
	node := newFinding("node.memory-pressure", "Node", "node")
	node.Resource.Namespace = ""
	findings := []diagnostics.Finding{
		newFinding("pod.oom-killed", "Pod", "api"), newFinding("pod.volume-mount", "Pod", "api"),
		newFinding("deployment.replicas", "Deployment", "api-deploy"), newFinding("pod.crash-loop", "Pod", "stale"),
		newFinding("service.no-ready-endpoint", "Service", "by-selector"),
		newFinding("service.no-ready-endpoint", "Service", "by-endpoint"),
		newFinding("pvc.pv-inconsistent", "PersistentVolumeClaim", "claim"),
		node,
	}
	groups := Build(namespace, data, findings)
	if len(groups) != 2 || groups[0].PossibleCause.RuleID != "node.memory-pressure" ||
		groups[1].PossibleCause.RuleID != "pvc.pv-inconsistent" {
		t.Fatalf("unexpected candidates: %+v", groups)
	}
	for _, group := range groups {
		if group.Confidence != "possible" || len(group.Affected) != 4 || len(group.Recommendations) != 1 {
			t.Fatalf("incorrect confidence or deduplication: %+v", group)
		}
		for _, evidence := range group.Evidence {
			if !slices.ContainsFunc(findings, func(f diagnostics.Finding) bool { return evidenceRef(f) == evidence }) {
				t.Fatalf("unknown evidence reference: %+v", evidence)
			}
		}
		kinds := make(map[string]int)
		for _, link := range group.Links {
			kinds[link.Kind]++
			if link.From.Name == "stale" || link.To.Name == "stale" {
				t.Fatalf("linked stale relationship: %+v", link)
			}
		}
		if kinds["controller-owner"] != 2 || kinds["service-selector"] != 1 || kinds["endpoint-target"] != 1 {
			t.Fatalf("incorrect relationship evidence: %+v", kinds)
		}
	}
	if len(groups[0].Links) != 5 || len(groups[1].Links) != 6 {
		t.Fatalf("missing upstream relationship evidence: %+v", groups)
	}
	slices.Reverse(findings)
	slices.Reverse(data.Pods.Items)
	slices.Reverse(data.Network.Services.Items)
	if reversed := Build(namespace, data, findings); !reflect.DeepEqual(groups, reversed) {
		t.Fatalf("collection order changed groups: %+v vs %+v", groups, reversed)
	}
}

func TestCorrelationRequiresEvidence(t *testing.T) {
	data := kube.NamespaceData{Pods: fixture[kube.Pod](t, `[{"metadata":{"name":"api","namespace":"test"}}]`)}
	finding := diagnostics.Finding{RuleID: "pod.crash-loop", Resource: diagnostics.Resource{Kind: "Pod", Name: "api", Namespace: "test"}}
	if groups := Build("test", data, []diagnostics.Finding{finding}); len(groups) != 0 {
		t.Fatalf("isolated symptom fabricated a cross-resource correlation: %+v", groups)
	}
}
