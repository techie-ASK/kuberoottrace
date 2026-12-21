package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/techie-ASK/kuberoottrace/internal/kube"
	"github.com/techie-ASK/kuberoottrace/internal/report"
	"github.com/techie-ASK/kuberoottrace/internal/snapshot"
)

func TestOfflineSnapshotCommands(t *testing.T) {
	path := filepath.Join(t.TempDir(), "demo.json")
	factory := func(string, string) (kube.NamespaceReader, error) {
		t.Fatal("offline command opened a cluster client")
		return nil, errors.New("unexpected client")
	}
	for _, tt := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"demo", "--snapshot-out", path}, 1, "CrashLoopBackOff"},
		{[]string{"analyze", path, "-o", "html"}, 1, "offline report"},
		{[]string{"analyze", filepath.Join("..", "..", "examples", "demo.snapshot.json"), "-o", "json"}, 1, "CrashLoopBackOff"},
		{[]string{"compare", path, path, "-o", "json"}, 0, "coverage_uncertain"},
		{[]string{"demo", "--snapshot-out", path}, 2, "could not create a new snapshot"},
	} {
		var stdout, stderr bytes.Buffer
		if code := Run(context.Background(), tt.args, &stdout, &stderr, "dev", factory); code != tt.code ||
			!strings.Contains(stdout.String()+stderr.String(), tt.want) {
			t.Fatalf("%v: exit %d stdout %q stderr %q", tt.args, code, &stdout, &stderr)
		}
	}
}

type readerFunc func(context.Context, string) kube.Collection[kube.Pod]

func (f readerFunc) ReadNamespace(ctx context.Context, scope kube.Scope) kube.NamespaceData {
	return kube.NamespaceData{
		Pods: f(ctx, scope.Namespace), Events: kube.Collection[kube.PodEvent]{State: kube.Complete},
		Jobs: kube.Collection[kube.Job]{State: kube.Complete}, Deployments: kube.Collection[kube.Controller]{State: kube.Complete},
		StatefulSets: kube.Collection[kube.Controller]{State: kube.Complete}, DaemonSets: kube.Collection[kube.Controller]{State: kube.Complete},
		Network:        kube.SkippedNetwork(),
		Infrastructure: kube.SkippedInfrastructure(),
		ReplicaSets:    kube.Collection[kube.ReplicaSet]{State: kube.Skipped},
	}
}

func TestOfflineCommands(t *testing.T) {
	factory := func(string, string) (kube.NamespaceReader, error) {
		t.Fatal("offline command tried to open a Kubernetes client")
		return nil, errors.New("unexpected client")
	}
	var firstJSON string
	for _, tt := range []struct {
		args []string
		code int
		want string
	}{
		{nil, 0, "Available Commands"},
		{[]string{"help", "check"}, 0, "--context"},
		{[]string{"version"}, 0, "test-version"},
		{[]string{"demo"}, 1, "Evidence: state.waiting.reason=CrashLoopBackOff"},
		{[]string{"demo", "-o", "json"}, 1, "schema_version"},
		{[]string{"demo", "-o", "json"}, 1, "schema_version"},
	} {
		var stdout, stderr bytes.Buffer
		if code := Run(context.Background(), tt.args, &stdout, &stderr, "test-version", factory); code != tt.code ||
			!strings.Contains(stdout.String(), tt.want) || stderr.Len() != 0 {
			t.Fatalf("%v: exit %d stdout %q stderr %q", tt.args, code, &stdout, &stderr)
		}
		if slices.Contains(tt.args, "json") {
			if firstJSON != "" && stdout.String() != firstJSON {
				t.Fatal("demo JSON changed between runs")
			}
			firstJSON = stdout.String()
		}
	}
}

func TestRejectInvalidInputsBeforeClient(t *testing.T) {
	factory := func(string, string) (kube.NamespaceReader, error) {
		t.Fatal("invalid input reached client creation")
		return nil, errors.New("unexpected client")
	}
	for _, args := range [][]string{
		{"check"}, {"check", "--context=x"}, {"check", "--context= ", "--namespace=default"},
		{"check", "--context=x", "--namespace=../default"},
		{"check", "--context=x", "--namespace=default", "--dns-namespace=../default"},
		{"check", "--context=x", "--namespace=default", "--timeout=0s"},
		{"check", "--context=x", "--namespace=default", "--timeout=11m"},
		{"check", "--context=x", "--namespace=default", "--output=bogus"}, {"demo", "--output=bogus"},
		{"check", "--context=x", "--namespace=default", "--snapshot-out=capture.json"},
		{"check", "--context=x", "--namespace=default", "--snapshot-out=capture.json", "--cluster-id=https://server.example"},
		{"check", "--context=x", "--namespace=default", "--cluster-id=cluster-a"},
		{"check", "--unknown"}, {"demo", "extra"},
	} {
		var stdout, stderr bytes.Buffer
		if code := Run(context.Background(), args, &stdout, &stderr, "dev", factory); code != 2 ||
			stdout.Len() != 0 || stderr.Len() == 0 {
			t.Fatalf("%v: exit %d stdout %q stderr %q", args, code, &stdout, &stderr)
		}
	}
}

func TestLiveSnapshotScopes(t *testing.T) {
	factory := func(string, string) (kube.NamespaceReader, error) {
		return readerFunc(func(context.Context, string) kube.Collection[kube.Pod] {
			return kube.Collection[kube.Pod]{State: kube.Complete}
		}), nil
	}
	dir := t.TempDir()
	paths := []string{filepath.Join(dir, "before.json"), filepath.Join(dir, "after.json")}
	for i, id := range []string{"cluster-a", "cluster-b"} {
		var stdout, stderr bytes.Buffer
		args := []string{"check", "--context=private-context", "--kubeconfig=private-config", "--namespace=test",
			"--dns-namespace=kube-system", "--cluster-scope", "--snapshot-out", paths[i], "--cluster-id", id}
		if code := Run(context.Background(), args, &stdout, &stderr, "dev", factory); code != 0 {
			t.Fatalf("capture exit %d, stderr %q", code, &stderr)
		}
		s, err := snapshot.Read(paths[i])
		want := snapshot.Scope{ClusterID: id, DNSNamespace: "kube-system", ClusterScope: true}
		if err != nil || s.Scope == nil || *s.Scope != want || s.Report.Namespace != "test" {
			t.Fatalf("wrong recorded scope: %+v, %v", s.Scope, err)
		}
	}
	noClient := func(string, string) (kube.NamespaceReader, error) {
		t.Fatal("comparison opened a cluster client")
		return nil, errors.New("unexpected client")
	}
	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), []string{"compare", paths[0], paths[1], "-o", "json"}, &stdout, &stderr, "dev", noClient)
	if code != 2 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "cluster IDs differ") {
		t.Fatalf("comparison exit %d, stdout %q, stderr %q", code, &stdout, &stderr)
	}
}

func TestLiveScopeAndExitCodes(t *testing.T) {
	for _, tt := range []struct {
		state kube.State
		want  string
		code  int
	}{
		{kube.Complete, "healthy", 0},
		{kube.Incomplete, "incomplete", 2},
		{kube.PermissionDenied, "permission-denied", 2},
		{kube.Unsupported, "unsupported", 2},
	} {
		t.Run(string(tt.state), func(t *testing.T) {
			factory := func(path, name string) (kube.NamespaceReader, error) {
				if path != "fixture" || name != "explicit" {
					t.Fatalf("wrong kubeconfig selection: %q %q", path, name)
				}
				return readerFunc(func(ctx context.Context, namespace string) kube.Collection[kube.Pod] {
					deadline, bounded := ctx.Deadline()
					if namespace != "testing" || !bounded || time.Until(deadline) > time.Second {
						t.Fatalf("wrong collection scope: %s %v", namespace, deadline)
					}
					return kube.Collection[kube.Pod]{State: tt.state}
				}), nil
			}
			var stdout, stderr bytes.Buffer
			code := Run(context.Background(), []string{"check", "--context=explicit", "-n", "testing",
				"--kubeconfig=fixture", "--timeout=1s", "-o", "json"}, &stdout, &stderr, "dev", factory)
			var output report.Report
			if code != tt.code || stderr.Len() != 0 || json.Unmarshal(stdout.Bytes(), &output) != nil ||
				output.Namespace != "testing" || len(output.Checks) < 2 || output.Checks[0].Status != tt.want {
				t.Fatalf("exit %d stdout %q stderr %q", code, &stdout, &stderr)
			}
		})
	}
}
