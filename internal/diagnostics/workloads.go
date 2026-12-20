package diagnostics

import (
	"fmt"

	"github.com/techie-ASK/kuberoottrace/internal/kube"
	"k8s.io/apimachinery/pkg/util/validation"
)

type workloadRule[T any] struct {
	id, severity, cause, action string
	evidence                    func(T) string
}

var jobRules = []workloadRule[kube.Job]{
	{
		"job.failed", "warning",
		"The Job controller reported failure. The failing task or retry limit needs investigation.",
		"Review Job conditions and the status of its Pods.",
		func(job kube.Job) string {
			if condition(job.Status.Conditions, "Failed", "True", "") {
				return "Failed=True"
			}
			return ""
		},
	},
	{
		"job.incomplete", "info",
		"The Job has not reported completion. Active work and controller delays are possible.",
		"Check the Job's age and whether its Pods are making progress.",
		func(job kube.Job) string {
			if job.Spec.Suspend || condition(job.Status.Conditions, "Failed", "True", "") ||
				condition(job.Status.Conditions, "Complete", "True", "") {
				return ""
			}
			return fmt.Sprintf("Complete=True absent; active=%d", job.Status.Active)
		},
	},
}

var deploymentRules = []workloadRule[kube.Controller]{
	replicaRule("deployment.replicas", "availableReplicas", func(c kube.Controller) int32 { return c.Status.AvailableReplicas }),
	{
		"deployment.rollout-stalled", "warning",
		"The Deployment controller reported that progress exceeded its deadline.",
		"Review new ReplicaSet Pods and their scheduling, image pull, readiness, and restart evidence.",
		func(c kube.Controller) string {
			if !c.Spec.Paused && condition(c.Status.Conditions, "Progressing", "False", "ProgressDeadlineExceeded") {
				return "Progressing=False; reason=ProgressDeadlineExceeded"
			}
			return ""
		},
	},
}

var statefulSetRules = []workloadRule[kube.Controller]{
	replicaRule("statefulset.replicas", "readyReplicas", func(c kube.Controller) int32 { return c.Status.ReadyReplicas }),
}

var daemonSetRules = []workloadRule[kube.Controller]{{
	"daemonset.readiness", "warning",
	"Fewer DaemonSet Pods are ready than the number of nodes the controller expects.",
	"Review scheduling, taints, and readiness of the DaemonSet Pods on eligible nodes.",
	func(c kube.Controller) string {
		if c.Status.NumberReady < c.Status.DesiredNumberScheduled {
			return fmt.Sprintf("numberReady=%d; desiredNumberScheduled=%d", c.Status.NumberReady, c.Status.DesiredNumberScheduled)
		}
		return ""
	},
}}

func replicaRule(id, field string, actual func(kube.Controller) int32) workloadRule[kube.Controller] {
	return workloadRule[kube.Controller]{
		id, "warning",
		"The controller reports fewer replicas than desired. Scaling or rollout may still be in progress.",
		"Review rollout status and the state of newly created Pods.",
		func(c kube.Controller) string {
			desired := int32(1)
			if c.Spec.Replicas != nil {
				desired = *c.Spec.Replicas
			}
			observed := actual(c)
			if observed < desired {
				return fmt.Sprintf("%s=%d; spec.replicas=%d", field, observed, desired)
			}
			return ""
		},
	}
}

func condition(conditions []kube.Condition, kind, status, reason string) bool {
	for _, c := range conditions {
		if c.Type == kind && c.Status == status && (reason == "" || c.Reason == reason) {
			return true
		}
	}
	return false
}

func EvaluateNamespace(namespace string, data kube.NamespaceData) Result {
	result := EvaluatePods(namespace, data.Pods)
	eventChecks(&result, namespace, data.Pods, data.Events)
	assess(&result, namespace, "Job", data.Jobs, jobRules,
		func(job kube.Job) (kube.Metadata, bool) { return job.Metadata, true })
	controller := func(c kube.Controller) (kube.Metadata, bool) {
		return c.Metadata, c.Metadata.Generation > 0 && c.Status.ObservedGeneration >= c.Metadata.Generation
	}
	assess(&result, namespace, "Deployment", data.Deployments, deploymentRules, controller)
	assess(&result, namespace, "StatefulSet", data.StatefulSets, statefulSetRules, controller)
	assess(&result, namespace, "DaemonSet", data.DaemonSets, daemonSetRules, controller)
	evaluateNetwork(&result, namespace, data.Pods, data.Network, controller)
	evaluateInfrastructure(&result, namespace, data.Pods, data.Infrastructure)
	result.Checks = append(result.Checks, initialCheck("correlation.controller-owners", data.ReplicaSets.State, data.ReplicaSets.Note))
	result.orderFindings()
	return result
}

func initialCheck(id string, state kube.State, note string) Check {
	switch state {
	case kube.Complete:
		return Check{RuleID: id, Status: "healthy"}
	case "":
		return Check{RuleID: id, Status: "incomplete", Note: "collection state unavailable"}
	default:
		return Check{RuleID: id, Status: string(state), Note: note}
	}
}

func assess[T any](result *Result, namespace, kind string, data kube.Collection[T], rules []workloadRule[T],
	identity func(T) (kube.Metadata, bool)) {
	for _, rule := range rules {
		check := initialCheck(rule.id, data.State, data.Note)
		for _, item := range data.Items {
			meta, current := identity(item)
			if meta.Namespace != namespace || len(validation.IsDNS1123Subdomain(meta.Name)) != 0 || !current {
				if data.State == kube.Complete {
					check.Status, check.Note = "incomplete", "invalid, stale or out-of-scope workload data was ignored"
				}
				continue
			}
			if evidence := rule.evidence(item); evidence != "" {
				result.Findings = append(result.Findings, Finding{
					RuleID: rule.id, Severity: rule.severity,
					Resource: Resource{Kind: kind, Namespace: namespace, Name: meta.Name},
					Subject:  "status", Evidence: evidence, ProbableCause: rule.cause,
					Confidence: "suspected", Recommendation: rule.action,
				})
				if check.Status == "healthy" {
					check.Status = "unhealthy"
				}
			}
		}
		result.Checks = append(result.Checks, check)
	}
}

func eventChecks(result *Result, namespace string, pods kube.Collection[kube.Pod], events kube.Collection[kube.PodEvent]) {
	podUIDs := make(map[string]string, len(pods.Items))
	for _, pod := range pods.Items {
		meta := pod.Metadata
		if meta.Namespace == namespace && meta.UID != "" && len(validation.IsDNS1123Subdomain(meta.Name)) == 0 {
			podUIDs[meta.UID] = meta.Name
		}
	}
	for _, rule := range podEventRules {
		check := initialCheck(rule.id, events.State, events.Note)
		if events.State == kube.Complete && pods.State != kube.Complete {
			check = initialCheck(rule.id, pods.State, pods.Note)
		}
		for _, event := range events.Items {
			name, exists := podUIDs[event.PodUID]
			if !exists || name != event.Pod || event.Namespace != namespace {
				continue
			}
			evidence := rule.evidence(event)
			if evidence == "" {
				continue
			}
			result.Findings = append(result.Findings, Finding{
				RuleID: rule.id, Severity: rule.severity, Resource: Resource{Kind: "Pod", Namespace: namespace, Name: name},
				Subject: "pod", Evidence: evidence, ProbableCause: rule.cause,
				Confidence: "suspected", Recommendation: rule.action,
			})
			if check.Status == "healthy" {
				check.Status = "unhealthy"
			}
		}
		result.Checks = append(result.Checks, check)
	}
}

var podEventRules = []workloadRule[kube.PodEvent]{
	newProbeRule("readiness"),
	newProbeRule("liveness"),
	{"pod.volume-mount", "warning", "Kubernetes recorded a Pod volume mount or attach failure.",
		"Review volume binding, the CSI driver's status and the Pod's mount configuration.",
		func(event kube.PodEvent) string {
			switch event.VolumeFailure {
			case "FailedMount", "FailedAttachVolume":
				return "Event reason=" + event.VolumeFailure
			default:
				return ""
			}
		}},
	{"pod.nfs-indicator", "info", "A Kubernetes volume event contained an NFS mount indicator. Its cause is undetermined.",
		"Check the NFS provisioner or export configuration and review mount errors through approved access.",
		func(event kube.PodEvent) string {
			if event.NFSIndicator {
				return "volume failure event contains an NFS mount indicator"
			}
			return ""
		}},
}

func newProbeRule(probe string) workloadRule[kube.PodEvent] {
	return workloadRule[kube.PodEvent]{"pod." + probe + "-probe", "warning",
		"Kubernetes recorded a probe failure for this Pod. The event may describe a past failure.",
		"Review probe configuration, timing, and the application's health behavior.",
		func(event kube.PodEvent) string {
			if event.Probe == probe {
				return "Event reason=Unhealthy; probe=" + probe
			}
			return ""
		}}
}
