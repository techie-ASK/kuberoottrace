package diagnostics

import (
	"fmt"

	"github.com/techie-ASK/kuberoottrace/internal/kube"
)

var podHealthRules = []podRule{
	{
		id: "pod.unschedulable", severity: "warning",
		cause:          "The scheduler reported that it could not place the Pod. The blocking constraint is undetermined.",
		recommendation: "Review scheduler events, Pod resource requests, affinity, quotas, and node taints.",
		match: func(pod kube.Pod) []observation {
			if unschedulable(pod) {
				return []observation{{"pod", "PodScheduled=False; reason=Unschedulable"}}
			}
			return nil
		},
	},
	{
		id: "pod.pending", severity: "info",
		cause:          "The Pod is awaiting startup. Pending can be a normal transitional state.",
		recommendation: "Check how long the Pod has been pending, then inspect its scheduling and startup events.",
		match: func(pod kube.Pod) []observation {
			if pod.Status.Phase == "Pending" && !unschedulable(pod) {
				return []observation{{"pod", "phase=Pending"}}
			}
			return nil
		},
	},
	{
		id: "pod.image-pull", severity: "warning",
		cause:          "The kubelet reported an image pull failure. Access, image references, and registry availability are possible causes.",
		recommendation: "Verify the image name, tag or digest, registry access, and pull credential configuration.",
		match: containerRule(func(status kube.ContainerStatus) string {
			if status.State.Waiting != nil {
				switch status.State.Waiting.Reason {
				case "ErrImagePull", "ImagePullBackOff":
					return "state.waiting.reason=" + status.State.Waiting.Reason
				}
			}
			return ""
		}),
	},
	{
		id: "pod.init-failed", severity: "warning",
		cause:          "An init container exited unsuccessfully. Check its initialization steps and prerequisites.",
		recommendation: "Review the init container command, exit code and required configuration or services.",
		match: func(pod kube.Pod) []observation {
			var found []observation
			for _, status := range pod.Status.InitContainers {
				if state := status.State.Terminated; state != nil && state.ExitCode != 0 {
					found = append(found, observation{"init/" + status.Name, fmt.Sprintf("state.terminated.exitCode=%d", state.ExitCode)})
				}
			}
			return found
		},
	},
	{
		id: "pod.repeated-restarts", severity: "info",
		cause:          "The kubelet reported multiple restarts. The cumulative count provides no time window or failure reason.",
		recommendation: "Check the last termination and management events for the affected container.",
		match: containerRule(func(status kube.ContainerStatus) string {
			const minimumRestarts = 3
			if status.Restarts >= minimumRestarts {
				return fmt.Sprintf("restartCount=%d", status.Restarts)
			}
			return ""
		}),
	},
	{
		id: "pod.resource-bounds", severity: "warning",
		cause:          "A declared CPU or memory request exceeds the corresponding limit.",
		recommendation: "Adjust the workload's resource request and limit to match its intended capacity.",
		match: func(pod kube.Pod) []observation {
			var found []observation
			for _, group := range []struct {
				prefix string
				specs  []kube.ContainerSpec
			}{{"container/", pod.Spec.Containers}, {"init/", pod.Spec.InitContainers}} {
				for _, container := range group.specs {
					subject := group.prefix + container.Name
					requests, limits := container.Resources.Requests, container.Resources.Limits
					if requests.CPU != nil && limits.CPU != nil && requests.CPU.Cmp(*limits.CPU) > 0 {
						found = append(found, observation{subject, "resources.requests.cpu exceeds resources.limits.cpu"})
					}
					if requests.Memory != nil && limits.Memory != nil && requests.Memory.Cmp(*limits.Memory) > 0 {
						found = append(found, observation{subject, "resources.requests.memory exceeds resources.limits.memory"})
					}
				}
			}
			return found
		},
	},
}

func unschedulable(pod kube.Pod) bool {
	for _, condition := range pod.Status.Conditions {
		if condition.Type == "PodScheduled" && condition.Status == "False" && condition.Reason == "Unschedulable" {
			return true
		}
	}
	return false
}
