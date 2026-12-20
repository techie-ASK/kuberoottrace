package diagnostics

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/techie-ASK/kuberoottrace/internal/kube"
)

func TestStorageRules(t *testing.T) {
	input := kube.NamespaceData{
		Network: kube.SkippedNetwork(),
		Pods:    fixtureList[kube.Pod](t, `[{"metadata":{"name":"api","namespace":"test","uid":"pod-current"}}]`),
		Events: fixtureList[kube.PodEvent](t, `[
			{"metadata":{"namespace":"test"},"reason":"FailedMount","message":"mount.nfs: private export and credential","involvedObject":{"kind":"Pod","namespace":"test","name":"api","uid":"pod-current"}},
			{"metadata":{"namespace":"test"},"reason":"FailedAttachVolume","message":"private attach error","involvedObject":{"kind":"Pod","namespace":"test","name":"api","uid":"pod-old"}}
		]`),
		Infrastructure: kube.InfrastructureData{
			Claims: fixtureList[kube.Claim](t, `[
				{"metadata":{"name":"pending","namespace":"test"},"spec":{"storageClassName":"unknown"},"status":{"phase":"Pending"}},
				{"metadata":{"name":"lost","namespace":"test"},"status":{"phase":"Lost"}},
				{"metadata":{"name":"wrong","namespace":"test","uid":"claim-current"},"spec":{"volumeName":"pv","storageClassName":"known"},"status":{"phase":"Bound"}},
				{"metadata":{"name":"missing","namespace":"test"},"spec":{"volumeName":"gone"},"status":{"phase":"Bound"}},
				{"metadata":{"name":"empty","namespace":"test"},"spec":{"storageClassName":""},"status":{"phase":"Bound"}}
			]`),
			Volumes: fixtureList[kube.Volume](t, `[
				{"metadata":{"name":"pv"},"spec":{"storageClassName":"known","claimRef":{"name":"wrong","namespace":"test","uid":"claim-old"}},"status":{"phase":"Bound"}}
			]`),
			StorageClasses: fixtureList[kube.StorageClass](t, `[{"metadata":{"name":"known"}}]`),
			Nodes:          kube.Collection[kube.Node]{State: kube.Skipped},
		},
	}
	result := EvaluateNamespace("test", input)
	checkFindingNames(t, result, []string{
		"pvc.binding/empty", "pvc.binding/lost", "pvc.binding/pending", "pvc.pv-inconsistent/missing",
		"pvc.pv-inconsistent/wrong", "pvc.storage-class-missing/pending", "pod.nfs-indicator/api", "pod.volume-mount/api",
	})
	output, err := json.Marshal(result)
	if err != nil || strings.Contains(string(output), "private") {
		t.Fatalf("unexpected raw Event data in report: %s (%v)", output, err)
	}

	input.Infrastructure.Volumes = kube.Collection[kube.Volume]{State: kube.PermissionDenied}
	input.Infrastructure.StorageClasses = kube.Collection[kube.StorageClass]{State: kube.Unsupported}
	partial := EvaluateNamespace("test", input)
	for _, check := range partial.Checks {
		if (check.RuleID == "pvc.pv-inconsistent" && check.Status != "permission-denied") ||
			(check.RuleID == "pvc.storage-class-missing" && check.Status != "unsupported") {
			t.Fatalf("unexpected partial result: %+v", check)
		}
	}
	checkFindingNames(t, partial, []string{
		"pvc.binding/empty", "pvc.binding/lost", "pvc.binding/pending", "pod.nfs-indicator/api", "pod.volume-mount/api",
	})
}

func TestNodeRules(t *testing.T) {
	input := kube.NamespaceData{
		Network: kube.SkippedNetwork(),
		Pods: fixtureList[kube.Pod](t, `[
			{"metadata":{"name":"blocked","namespace":"test"},"spec":{"nodeSelector":{"pool":"default"},"containers":[{"name":"app","resources":{"requests":{"cpu":"2"}}}]},"status":{"conditions":[{"type":"PodScheduled","status":"False","reason":"Unschedulable"}]}},
			{"metadata":{"name":"tolerated","namespace":"test"},"spec":{"nodeSelector":{"pool":"default"},"resources":{"requests":{"cpu":"500m"}},"containers":[{"name":"app","resources":{"requests":{"cpu":"2"}}}],"tolerations":[{"key":"dedicated","operator":"Exists"}]},"status":{"conditions":[{"type":"PodScheduled","status":"False","reason":"Unschedulable"}]}},
			{"metadata":{"name":"selector","namespace":"test"},"spec":{"nodeSelector":{"pool":"missing"}},"status":{"conditions":[{"type":"PodScheduled","status":"False","reason":"Unschedulable"}]}}
		]`),
		Infrastructure: kube.InfrastructureData{
			Nodes: fixtureList[kube.Node](t, `[
				{"metadata":{"name":"ready","labels":{"pool":"default"}},"spec":{"taints":[{"key":"dedicated","value":"restricted","effect":"NoSchedule"}]},"status":{"allocatable":{"cpu":"1","memory":"1Gi"},"conditions":[{"type":"Ready","status":"True"}]}},
				{"metadata":{"name":"cordoned"},"spec":{"unschedulable":true},"status":{"conditions":[{"type":"Ready","status":"True"}]}},
				{"metadata":{"name":"unhealthy"},"status":{"conditions":[{"type":"Ready","status":"Unknown"},{"type":"MemoryPressure","status":"True"},{"type":"DiskPressure","status":"True"},{"type":"PIDPressure","status":"True"}]}}
			]`),
		},
	}
	result := EvaluateNamespace("test", input)
	checkFindingNames(t, result, []string{
		"node.cordoned/cordoned", "node.disk-pressure/unhealthy", "node.memory-pressure/unhealthy",
		"node.pid-pressure/unhealthy", "node.readiness/unhealthy", "pod.unschedulable/blocked",
		"pod.unschedulable/selector", "pod.unschedulable/tolerated", "pod.node-taints/blocked",
		"pod.node-capacity/blocked", "pod.node-selector/selector",
	})
	input.Infrastructure.Nodes = kube.Collection[kube.Node]{State: kube.Skipped}
	skipped := EvaluateNamespace("test", input)
	checkFindingNames(t, skipped, []string{
		"pod.unschedulable/blocked", "pod.unschedulable/selector", "pod.unschedulable/tolerated",
	})
}

func checkFindingNames(t *testing.T, result Result, want []string) {
	t.Helper()
	var got []string
	for _, f := range result.Findings {
		got = append(got, f.RuleID+"/"+f.Resource.Name)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("expected %v, got %v", want, got)
	}
}
