package diagnostics

import (
	"cmp"
	"slices"

	"github.com/techie-ASK/kuberoottrace/internal/kube"
	"k8s.io/apimachinery/pkg/util/validation"
)

type Resource struct {
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

type Finding struct {
	RuleID         string   `json:"rule_id"`
	Severity       string   `json:"severity"`
	Resource       Resource `json:"resource"`
	Subject        string   `json:"subject"`
	Evidence       string   `json:"evidence"`
	ProbableCause  string   `json:"probable_cause"`
	Confidence     string   `json:"confidence"`
	Recommendation string   `json:"recommendation"`
}

type Check struct {
	RuleID string `json:"rule_id"`
	Status string `json:"status"`
	Note   string `json:"note,omitempty"`
}

type Result struct {
	Checks   []Check   `json:"checks"`
	Findings []Finding `json:"findings"`
}

type observation struct {
	subject  string
	evidence string
}

type podRule struct {
	id, severity, cause, recommendation string
	match                               func(kube.Pod) []observation
}

var podRules = append([]podRule{
	{
		id: "pod.crash-loop", severity: "warning",
		cause:          "Kubernetes is delaying repeated restarts. The underlying failure is undetermined.",
		recommendation: "Review the affected container's exit status, startup configuration, and probe events.",
		match: containerRule(func(status kube.ContainerStatus) string {
			if status.State.Waiting != nil && status.State.Waiting.Reason == "CrashLoopBackOff" {
				return "state.waiting.reason=CrashLoopBackOff"
			}
			return ""
		}),
	},
	{
		id: "pod.oom-killed", severity: "warning",
		cause:          "A container or node memory constraint may have triggered an out-of-memory kill.",
		recommendation: "Compare the container's memory limit and usage with node memory pressure at the time of termination.",
		match: containerRule(func(status kube.ContainerStatus) string {
			if status.State.Terminated != nil && status.State.Terminated.Reason == "OOMKilled" {
				return "state.terminated.reason=OOMKilled"
			}
			if status.LastState.Terminated != nil && status.LastState.Terminated.Reason == "OOMKilled" {
				return "lastState.terminated.reason=OOMKilled"
			}
			return ""
		}),
	},
}, podHealthRules...)

func containerRule(match func(kube.ContainerStatus) string) func(kube.Pod) []observation {
	return func(pod kube.Pod) []observation {
		var found []observation
		groups := []struct {
			name       string
			containers []kube.ContainerStatus
		}{
			{"container/", pod.Status.Containers},
			{"init/", pod.Status.InitContainers},
		}
		for _, group := range groups {
			for _, container := range group.containers {
				if evidence := match(container); evidence != "" {
					found = append(found, observation{group.name + container.Name, evidence})
				}
			}
		}
		return found
	}
}

func EvaluatePods(namespace string, collection kube.Collection[kube.Pod]) Result {
	result := Result{Checks: []Check{}, Findings: []Finding{}}
	validPods := make([]kube.Pod, 0, len(collection.Items))
	for _, pod := range collection.Items {
		if pod.Metadata.Namespace != namespace || len(validation.IsDNS1123Subdomain(pod.Metadata.Name)) != 0 ||
			!validContainers(pod.Status.Containers) || !validContainers(pod.Status.InitContainers) ||
			!validSpecContainers(pod.Spec.Containers) || !validSpecContainers(pod.Spec.InitContainers) {
			if collection.State == kube.Complete {
				collection.State, collection.Note = kube.Incomplete, "invalid or out-of-scope Pod data was ignored"
			}
			continue
		}
		validPods = append(validPods, pod)
	}
	for _, rule := range podRules {
		check := Check{RuleID: rule.id, Status: "healthy"}
		if collection.State != kube.Complete {
			check.Status, check.Note = string(collection.State), collection.Note
		}
		for _, pod := range validPods {
			for _, observed := range rule.match(pod) {
				result.Findings = append(result.Findings, Finding{
					RuleID: rule.id, Severity: rule.severity,
					Resource: Resource{Kind: "Pod", Namespace: namespace, Name: pod.Metadata.Name},
					Subject:  observed.subject, Evidence: observed.evidence, ProbableCause: rule.cause,
					Confidence: "suspected", Recommendation: rule.recommendation,
				})
				if collection.State == kube.Complete {
					check.Status = "unhealthy"
				}
			}
		}
		result.Checks = append(result.Checks, check)
	}
	result.orderFindings()
	return result
}

func (result *Result) orderFindings() {
	slices.SortFunc(result.Findings, func(a, b Finding) int {
		return cmp.Or(cmp.Compare(a.Resource.Namespace, b.Resource.Namespace), cmp.Compare(a.Resource.Kind, b.Resource.Kind),
			cmp.Compare(a.Resource.Name, b.Resource.Name), cmp.Compare(a.RuleID, b.RuleID),
			cmp.Compare(a.Subject, b.Subject), cmp.Compare(a.Evidence, b.Evidence))
	})
	result.Findings = slices.Compact(result.Findings)
}

func validContainers(containers []kube.ContainerStatus) bool {
	for _, container := range containers {
		if len(validation.IsDNS1123Label(container.Name)) != 0 {
			return false
		}
	}
	return true
}

func validSpecContainers(containers []kube.ContainerSpec) bool {
	for _, container := range containers {
		if len(validation.IsDNS1123Label(container.Name)) != 0 {
			return false
		}
	}
	return true
}
