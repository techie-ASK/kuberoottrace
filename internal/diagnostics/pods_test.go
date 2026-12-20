package diagnostics

import (
	"reflect"
	"testing"

	"github.com/techie-ASK/kuberoottrace/internal/kube"
)

func TestPodRules(t *testing.T) {
	waiting := func(reason string) kube.ContainerState {
		return kube.ContainerState{Waiting: &kube.Reason{Reason: reason}}
	}
	terminated := func(reason string) kube.ContainerState {
		return kube.ContainerState{Terminated: &kube.Reason{Reason: reason}}
	}
	tests := []struct {
		name, rule, evidence, subject string
		status                        kube.ContainerStatus
		init                          bool
	}{
		{"crash loop", "pod.crash-loop", "state.waiting.reason=CrashLoopBackOff", "container/api", kube.ContainerStatus{Name: "api", State: waiting("CrashLoopBackOff")}, false},
		{"current OOM", "pod.oom-killed", "state.terminated.reason=OOMKilled", "container/api", kube.ContainerStatus{Name: "api", State: terminated("OOMKilled")}, false},
		{"historical init OOM", "pod.oom-killed", "lastState.terminated.reason=OOMKilled", "init/api", kube.ContainerStatus{Name: "api", LastState: terminated("OOMKilled")}, true},
		{"other termination", "", "", "", kube.ContainerStatus{Name: "api", State: terminated("Error")}, false},
		{"other wait", "", "", "", kube.ContainerStatus{Name: "api", State: waiting("ContainerCreating")}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pod := kube.Pod{Metadata: kube.Metadata{Namespace: "ns", Name: "pod"}}
			if tt.init {
				pod.Status.InitContainers = []kube.ContainerStatus{tt.status}
			} else {
				pod.Status.Containers = []kube.ContainerStatus{tt.status}
			}
			result := EvaluatePods("ns", kube.Collection[kube.Pod]{State: kube.Complete, Items: []kube.Pod{pod}})
			if tt.rule == "" {
				if len(result.Findings) != 0 || result.Checks[0].Status != "healthy" || result.Checks[1].Status != "healthy" {
					t.Fatalf("unexpected results: %+v", result)
				}
				return
			}
			if len(result.Findings) != 1 {
				t.Fatalf("expected one finding, got %+v", result)
			}
			found := result.Findings[0]
			if found.RuleID != tt.rule || found.Evidence != tt.evidence || found.Subject != tt.subject || found.Confidence != "suspected" {
				t.Fatalf("unexpected finding: %+v", found)
			}
		})
	}
}

func TestPodCollectionOrderingAndScope(t *testing.T) {
	pod := kube.Pod{
		Metadata: kube.Metadata{Namespace: "ns", Name: "z-pod"},
		Status: kube.PodStatus{Containers: []kube.ContainerStatus{{
			Name: "api", State: kube.ContainerState{Waiting: &kube.Reason{Reason: "CrashLoopBackOff"}},
		}}},
	}
	first, outside, hostile := pod, pod, pod
	first.Metadata.Name = "a-pod"
	outside.Metadata.Namespace = "other"
	hostile.Metadata.Name = "evil\x1b[0m"
	one := EvaluatePods("ns", kube.Collection[kube.Pod]{State: kube.Complete, Items: []kube.Pod{pod, outside, first, first, hostile}})
	two := EvaluatePods("ns", kube.Collection[kube.Pod]{State: kube.Complete, Items: []kube.Pod{first, hostile, pod, outside}})
	if !reflect.DeepEqual(one, two) || len(one.Findings) != 2 || one.Findings[0].Resource.Name != "a-pod" {
		t.Fatalf("unexpected ordering or deduplication: %+v vs %+v", one, two)
	}
	for _, check := range one.Checks {
		if check.Status != "incomplete" {
			t.Fatalf("malformed responses must not be healthy: %+v", check)
		}
	}
	partial := EvaluatePods("ns", kube.Collection[kube.Pod]{Items: []kube.Pod{pod}, State: kube.PermissionDenied, Note: "access denied"})
	if len(partial.Findings) != 1 || partial.Checks[0].Status != "permission-denied" {
		t.Fatalf("lost partial findings or coverage: %+v", partial)
	}
}
