package diagnostics

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/techie-ASK/kuberoottrace/internal/kube"
)

func TestWorkloadRules(t *testing.T) {
	deployment := kube.Controller{Metadata: kube.Metadata{Name: "app", Namespace: "test", Generation: 2}}
	two := int32(2)
	deployment.Spec.Replicas = &two
	deployment.Status.ObservedGeneration = 2
	deployment.Status.AvailableReplicas = 1
	deployment.Status.Conditions = []kube.Condition{{Type: "Progressing", Status: "False", Reason: "ProgressDeadlineExceeded"}}

	stale, paused, stateful, daemon := deployment, deployment, deployment, deployment
	stale.Metadata.Name = "stale"
	stale.Status.ObservedGeneration = 1
	paused.Metadata.Name = "paused"
	paused.Spec.Paused = true
	paused.Status.AvailableReplicas = 2
	stateful.Status.ReadyReplicas = 1
	daemon.Status.DesiredNumberScheduled, daemon.Status.NumberReady = 3, 2

	failed := kube.Job{Metadata: kube.Metadata{Name: "failed", Namespace: "test"}}
	failed.Status.Conditions = []kube.Condition{{Type: "Failed", Status: "True"}}
	running, done, suspended := failed, failed, failed
	running.Metadata.Name, done.Metadata.Name, suspended.Metadata.Name = "running", "done", "suspended"
	running.Status.Conditions, suspended.Status.Conditions = nil, nil
	running.Status.Active = 1
	done.Status.Conditions = []kube.Condition{{Type: "Complete", Status: "True"}}
	suspended.Spec.Suspend = true

	result := EvaluateNamespace("test", kube.NamespaceData{
		Pods:         kube.Collection[kube.Pod]{State: kube.Complete},
		Events:       kube.Collection[kube.PodEvent]{State: kube.Complete},
		Jobs:         kube.Collection[kube.Job]{State: kube.Complete, Items: []kube.Job{done, running, failed, suspended}},
		Deployments:  kube.Collection[kube.Controller]{State: kube.Complete, Items: []kube.Controller{stale, deployment, paused}},
		StatefulSets: kube.Collection[kube.Controller]{State: kube.PermissionDenied, Items: []kube.Controller{stateful}},
		DaemonSets:   kube.Collection[kube.Controller]{State: kube.Complete, Items: []kube.Controller{daemon}},
	})
	got := make([]string, 0, len(result.Findings))
	for _, f := range result.Findings {
		got = append(got, f.RuleID)
		if f.Evidence == "" || f.Resource.Namespace != "test" || f.Confidence != "suspected" {
			t.Fatalf("invalid finding: %+v", f)
		}
	}
	want := []string{"daemonset.readiness", "deployment.replicas", "deployment.rollout-stalled",
		"job.failed", "job.incomplete", "statefulset.replicas"}
	if !slices.Equal(got, want) {
		t.Fatalf("expected %v, got %v", want, got)
	}
	for _, check := range result.Checks {
		switch check.RuleID {
		case "deployment.replicas", "deployment.rollout-stalled":
			if check.Status != "incomplete" {
				t.Fatalf("stale deployment status was treated as current: %+v", check)
			}
		case "statefulset.replicas":
			if check.Status != "permission-denied" {
				t.Fatalf("partial result concealed permissions: %+v", check)
			}
		}
	}
}

func TestSanitizedProbeEvidence(t *testing.T) {
	const fixture = `[
	{"metadata":{"namespace":"test"},"reason":"Unhealthy","message":"Readiness probe failed: private value","involvedObject":{"kind":"Pod","namespace":"test","name":"api","uid":"current"}},
	{"metadata":{"namespace":"test"},"reason":"Unhealthy","message":"Liveness probe failed: private value","involvedObject":{"kind":"Pod","namespace":"test","name":"api","uid":"current"}},
	{"metadata":{"namespace":"test"},"reason":"Unhealthy","message":"Liveness probe failed: private value","involvedObject":{"kind":"Pod","namespace":"test","name":"api","uid":"old"}},
	{"metadata":{"namespace":"foreign"},"reason":"Unhealthy","message":"Liveness probe failed: private value","involvedObject":{"kind":"Pod","namespace":"test","name":"api","uid":"current"}},
	{"metadata":{"namespace":"test"},"reason":"Unknown","message":"Liveness probe failed: private value","involvedObject":{"kind":"Pod","namespace":"test","name":"api","uid":"current"}}
	]`
	var events []kube.PodEvent
	if err := json.Unmarshal([]byte(fixture), &events); err != nil {
		t.Fatal(err)
	}
	if events[0].Probe != "readiness" || events[1].Probe != "liveness" || events[3].Probe != "" || events[4].Probe != "" {
		t.Fatalf("unexpected probe classifications: %+v", events)
	}
	data := kube.NamespaceData{
		Pods: kube.Collection[kube.Pod]{State: kube.Complete, Items: []kube.Pod{{
			Metadata: kube.Metadata{Name: "api", Namespace: "test", UID: "current"},
		}}},
		Events: kube.Collection[kube.PodEvent]{State: kube.Complete, Items: events},
	}
	result := EvaluateNamespace("test", data)
	if len(result.Findings) != 2 || result.Findings[0].RuleID != "pod.liveness-probe" || result.Findings[1].RuleID != "pod.readiness-probe" {
		t.Fatalf("unexpected probe findings: %+v", result.Findings)
	}
	sanitized, err := json.Marshal(result)
	if err != nil || strings.Contains(string(sanitized), "private value") {
		t.Fatalf("raw event content survived projection: %s (%v)", sanitized, err)
	}

	data.Events.Items = events[2:]
	if stale := EvaluateNamespace("test", data); len(stale.Findings) != 0 {
		t.Fatalf("stale or invalid events produced findings: %+v", stale.Findings)
	}
}
