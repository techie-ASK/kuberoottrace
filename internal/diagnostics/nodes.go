package diagnostics

import (
	"fmt"

	"github.com/techie-ASK/kuberoottrace/internal/kube"
	"k8s.io/apimachinery/pkg/api/resource"
)

var nodeRules = []workloadRule[kube.Node]{
	{"node.readiness", "warning", "The node's Ready condition indicates unhealthy or unknown readiness.",
		"Review the kubelet, node events and control plane connectivity.",
		func(node kube.Node) string {
			if condition(node.Status.Conditions, "Ready", "False", "") {
				return "Ready=False"
			}
			if condition(node.Status.Conditions, "Ready", "Unknown", "") {
				return "Ready=Unknown"
			}
			return ""
		}},
	pressureRule("node.memory-pressure", "MemoryPressure"),
	pressureRule("node.disk-pressure", "DiskPressure"),
	pressureRule("node.pid-pressure", "PIDPressure"),
	{"node.cordoned", "info", "The node spec marks the node unschedulable.",
		"Check whether planned maintenance or another operational constraint explains the cordon.",
		func(node kube.Node) string {
			if node.Spec.Unschedulable {
				return "spec.unschedulable=true"
			}
			return ""
		}},
}

func pressureRule(id, name string) workloadRule[kube.Node] {
	return workloadRule[kube.Node]{id, "warning",
		"The kubelet reports resource pressure. This condition provides no utilization measurement.",
		"Check node events and obtain resource measurements through an approved source.",
		func(node kube.Node) string {
			if condition(node.Status.Conditions, name, "True", "") {
				return name + "=True"
			}
			return ""
		}}
}

func evaluateNodes(result *Result, namespace string, pods kube.Collection[kube.Pod], nodes kube.Collection[kube.Node]) {
	assess(result, "", "Node", nodes, nodeRules, func(node kube.Node) (kube.Metadata, bool) {
		return node.Metadata.Metadata, true
	})
	eligible := make([]kube.Node, 0, len(nodes.Items))
	for _, node := range nodes.Items {
		if !validIdentity(node.Metadata.Metadata, "") {
			markInvalid(&nodes.State, &nodes.Note)
			continue
		}
		if !node.Spec.Unschedulable && condition(node.Status.Conditions, "Ready", "True", "") {
			eligible = append(eligible, node)
		}
	}
	rules := []workloadRule[kube.Pod]{
		{"pod.node-selector", "warning",
			"No Ready, uncordoned node matches the Pod's explicit node selector.",
			"Review the requested node labels and available nodes.",
			func(pod kube.Pod) string {
				if !placementPending(pod) || len(pod.Spec.NodeSelector) == 0 || len(eligible) == 0 {
					return ""
				}
				for _, node := range eligible {
					if nodeSelectorMatches(pod, node) {
						return ""
					}
				}
				return fmt.Sprintf("zero of %d Ready, uncordoned node(s) match nodeSelector", len(eligible))
			}},
		{"pod.node-taints", "warning",
			"Each observed Ready, uncordoned node matching nodeSelector has an untolerated hard taint.",
			"Review the scheduler events and compare node taints with Pod tolerations.",
			func(pod kube.Pod) string {
				return placementEvidence(pod, eligible, func(node kube.Node) bool { return hasHardTaint(pod, node) },
					"all %d matching node(s) have an untolerated NoSchedule or NoExecute taint")
			}},
		{"pod.node-capacity", "warning",
			"The declared Pod CPU or memory requests exceed allocatable capacity on all evaluated nodes.",
			"Compare Pod requests and node allocatable capacity. Check scheduler events for placement constraints.",
			func(pod kube.Pod) string {
				cpu, memory := requestedCompute(pod)
				return placementEvidence(pod, eligible, func(node kube.Node) bool {
					allocatable := node.Status.Allocatable
					return (allocatable.CPU != nil && cpu.Cmp(*allocatable.CPU) > 0) ||
						(allocatable.Memory != nil && memory.Cmp(*allocatable.Memory) > 0)
				}, "declared requests exceed allocatable CPU or memory on all %d matching node(s)")
			}},
	}
	assess(result, namespace, "Pod", need(pods, nodes.State, nodes.Note), rules,
		func(pod kube.Pod) (kube.Metadata, bool) { return pod.Metadata, true })
}

func placementPending(pod kube.Pod) bool {
	return pod.Spec.NodeName == "" && unschedulable(pod)
}

func nodeSelectorMatches(pod kube.Pod, node kube.Node) bool {
	for key, value := range pod.Spec.NodeSelector {
		if actual, ok := node.Metadata.Labels[key]; !ok || actual != value {
			return false
		}
	}
	return true
}

func placementEvidence(pod kube.Pod, nodes []kube.Node, blocked func(kube.Node) bool, pattern string) string {
	if !placementPending(pod) {
		return ""
	}
	matches := 0
	for _, node := range nodes {
		if !nodeSelectorMatches(pod, node) {
			continue
		}
		if !blocked(node) {
			return ""
		}
		matches++
	}
	if matches > 0 {
		return fmt.Sprintf(pattern, matches)
	}
	return ""
}

func hasHardTaint(pod kube.Pod, node kube.Node) bool {
	for _, taint := range node.Spec.Taints {
		if taint.Effect != "NoSchedule" && taint.Effect != "NoExecute" {
			continue
		}
		tolerated := false
		for _, toleration := range pod.Spec.Tolerations {
			if toleration.Effect != "" && taint.Effect != toleration.Effect {
				continue
			}
			switch toleration.Operator {
			case "Exists":
				tolerated = toleration.Key == "" || toleration.Key == taint.Key
			case "", "Equal":
				tolerated = toleration.Key == taint.Key && toleration.Value == taint.Value
			default:
				// An unfamiliar operator is insufficient evidence of a block.
				tolerated = true
			}
			if tolerated {
				break
			}
		}
		if !tolerated {
			return true
		}
	}
	return false
}

// Sum regular container requests as a lower bound. Pod-level values override that resource.
func requestedCompute(pod kube.Pod) (cpu, memory resource.Quantity) {
	for _, container := range pod.Spec.Containers {
		if value := container.Resources.Requests.CPU; value != nil {
			cpu.Add(*value)
		}
		if value := container.Resources.Requests.Memory; value != nil {
			memory.Add(*value)
		}
	}
	if value := pod.Spec.Resources.Requests.CPU; value != nil {
		cpu = *value
	}
	if value := pod.Spec.Resources.Requests.Memory; value != nil {
		memory = *value
	}
	return cpu, memory
}
