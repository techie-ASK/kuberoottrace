package diagnostics

import (
	"slices"
	"testing"

	"github.com/techie-ASK/kuberoottrace/internal/kube"
	"k8s.io/apimachinery/pkg/api/resource"
)

func TestPodHealthRules(t *testing.T) {
	quantity := func(value string) *resource.Quantity {
		q := resource.MustParse(value)
		return &q
	}
	api := kube.ContainerSpec{Name: "api"}
	api.Resources.Requests = kube.ComputeResources{CPU: quantity("1"), Memory: quantity("1Gi")}
	api.Resources.Limits = kube.ComputeResources{CPU: quantity("500m"), Memory: quantity("1024Mi")}
	tests := []struct {
		name  string
		state kube.PodStatus
		spec  []kube.ContainerSpec
		rules []string
	}{
		{name: "pending", state: kube.PodStatus{Phase: "Pending"}, rules: []string{"pod.pending"}},
		{name: "unschedulable", state: kube.PodStatus{Phase: "Pending", Conditions: []kube.Condition{
			{Type: "PodScheduled", Status: "False", Reason: "Unschedulable"},
		}}, rules: []string{"pod.unschedulable"}},
		{name: "unrelated reason", state: kube.PodStatus{Conditions: []kube.Condition{
			{Type: "Ready", Status: "False", Reason: "Unschedulable"},
		}}},
		{name: "image pull reasons", state: kube.PodStatus{Containers: []kube.ContainerStatus{
			{Name: "one", State: kube.ContainerState{Waiting: &kube.Reason{Reason: "ErrImagePull"}}},
			{Name: "two", State: kube.ContainerState{Waiting: &kube.Reason{Reason: "ImagePullBackOff"}}},
		}}, rules: []string{"pod.image-pull", "pod.image-pull"}},
		{name: "failed init and cumulative restarts", state: kube.PodStatus{InitContainers: []kube.ContainerStatus{
			{Name: "init", Restarts: 3, State: kube.ContainerState{Terminated: &kube.Reason{ExitCode: 1}}},
			{Name: "done", Restarts: 2, State: kube.ContainerState{Terminated: &kube.Reason{ExitCode: 0}}},
		}}, rules: []string{"pod.init-failed", "pod.repeated-restarts"}},
		{name: "compare equivalent units and flag only CPU", spec: []kube.ContainerSpec{api}, rules: []string{"pod.resource-bounds"}},
		{name: "omitted bounds or not comparable", spec: []kube.ContainerSpec{{Name: "api"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pod := kube.Pod{Metadata: kube.Metadata{Name: "app", Namespace: "test"},
				Status: tt.state, Spec: kube.PodSpec{Containers: tt.spec}}
			result := EvaluatePods("test", kube.Collection[kube.Pod]{Items: []kube.Pod{pod}, State: kube.Complete})
			var rules []string
			for _, finding := range result.Findings {
				rules = append(rules, finding.RuleID)
				if finding.Evidence == "" || finding.Confidence != "suspected" {
					t.Fatalf("missing evidence or confidence: %+v", finding)
				}
			}
			if !slices.Equal(rules, tt.rules) {
				t.Fatalf("expected %v, got %v", tt.rules, rules)
			}
		})
	}
}
