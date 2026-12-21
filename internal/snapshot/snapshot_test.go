package snapshot

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/techie-ASK/kuberoottrace/internal/correlation"
	"github.com/techie-ASK/kuberoottrace/internal/diagnostics"
	"github.com/techie-ASK/kuberoottrace/internal/report"
)

func fixture() Snapshot {
	return Snapshot{Version: version, Scope: &Scope{ClusterID: "cluster-a"}, Report: report.Report{SchemaVersion: report.SchemaVersion, Mode: "live", Namespace: "test",
		Result: diagnostics.Result{
			Checks: []diagnostics.Check{{RuleID: "pod.crash-loop", Status: "unhealthy"}},
			Findings: []diagnostics.Finding{{
				RuleID: "pod.crash-loop", Resource: diagnostics.Resource{Kind: "Pod", Namespace: "test", Name: "app"},
				Evidence:   "state.waiting.reason=CrashLoopBackOff",
				Confidence: "suspected",
			}},
		}}}
}

func TestRejectFabricatedSnapshotEvidence(t *testing.T) {
	for _, tt := range []struct {
		name   string
		mutate func(*Snapshot)
	}{
		{"confirmed cause", func(s *Snapshot) { s.Report.Findings[0].Confidence = "confirmed" }},
		{"duplicated evidence", func(s *Snapshot) { s.Report.Findings = append(s.Report.Findings, s.Report.Findings[0]) }},
		{"missing correlation evidence", func(s *Snapshot) {
			s.Report.Correlations = []correlation.Group{{Confidence: "possible"}}
		}},
		{"invalid resource", func(s *Snapshot) { s.Report.Findings[0].Resource.Name = "name\x1b[0m" }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			input := fixture()
			tt.mutate(&input)
			if err := input.validate(); err == nil {
				t.Fatal("invalid snapshot evidence was accepted")
			}
		})
	}
}

func TestSnapshotRoundTripAndOverwrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "captured.json")
	original := fixture()
	original.Scope.DNSNamespace = "kube-system"
	original.Scope.ClusterScope = true
	if err := Save(path, original.Report, *original.Scope); err != nil {
		t.Fatal(err)
	}
	if err := Save(path, original.Report, *original.Scope); err == nil {
		t.Fatal("existing snapshot was overwritten")
	}
	s, err := Read(path)
	if err != nil || s.Version != version || s.Scope == nil || *s.Scope != *original.Scope ||
		len(s.Report.Findings) != 1 || s.Report.Findings[0] != original.Report.Findings[0] {
		t.Fatalf("snapshot round trip failed: %+v (%v)", s, err)
	}
	for _, input := range []string{
		`{"snapshot_version":99}`, `{"snapshot_version":1,"unknown":true}`,
		`{"snapshot_version":1}{}`, `{"snapshot_version":1,"report":null}`,
	} {
		if err := os.WriteFile(path, []byte(input), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Read(path); err == nil {
			t.Fatalf("malformed snapshot accepted: %s", input)
		}
	}
}

func TestComparisonCoverageAndCompatibility(t *testing.T) {
	original, current := fixture(), fixture()
	current.Report.Findings = []diagnostics.Finding{}
	current.Report.Checks[0].Status = "permission-denied"
	comparison, err := Compare(original, current)
	if err != nil || comparison.SchemaVersion != 1 || !comparison.Changed() || len(comparison.CoverageUncertain) != 1 ||
		len(comparison.NoLongerObserved) != 0 || len(comparison.StatusChanges) != 1 {
		t.Fatalf("unexpected incomplete comparison: %+v (%v)", comparison, err)
	}
	current.Report.Checks[0].Status = "healthy"
	comparison, err = Compare(original, current)
	if err != nil || len(comparison.NoLongerObserved) != 1 || len(comparison.CoverageUncertain) != 0 {
		t.Fatalf("unexpected complete comparison: %+v (%v)", comparison, err)
	}
	comparison, err = Compare(current, original)
	if err != nil || len(comparison.NewEvidence) != 1 {
		t.Fatalf("newly observed evidence was lost: %+v (%v)", comparison, err)
	}
	var rendered bytes.Buffer
	if err := WriteComparison(&rendered, "text", comparison); err != nil || !bytes.Contains(rendered.Bytes(), []byte("New evidence (1)")) {
		t.Fatalf("unexpected comparison text: %q (%v)", &rendered, err)
	}
	comparison, err = Compare(original, original)
	if err != nil || comparison.Changed() {
		t.Fatalf("identical snapshots differ: %+v (%v)", comparison, err)
	}
	current.Report.Namespace = "other"
	if _, err := Compare(original, current); err == nil {
		t.Fatal("accepted incompatible namespaces")
	}
}

func TestComparisonRejectsDifferentCaptureScopes(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*Snapshot)
		want   string
	}{
		{"cluster", func(s *Snapshot) { s.Scope.ClusterID = "cluster-b" }, "cluster IDs differ"},
		{"namespace", func(s *Snapshot) { s.Report.Namespace = "other" }, "snapshot namespaces differ"},
		{"DNS namespace", func(s *Snapshot) { s.Scope.DNSNamespace = "kube-dns-alt" }, "DNS namespaces differ"},
		{"DNS disabled", func(s *Snapshot) { s.Scope.DNSNamespace = "" }, "DNS namespaces differ"},
		{"cluster-wide disabled", func(s *Snapshot) { s.Scope.ClusterScope = false }, "cluster-wide check settings differ"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before, after := fixture(), fixture()
			before.Scope.DNSNamespace, after.Scope.DNSNamespace = "kube-system", "kube-system"
			before.Scope.ClusterScope, after.Scope.ClusterScope = true, true
			// A finding vanishes on the other capture, which would otherwise be reported as resolved.
			after.Report.Findings = []diagnostics.Finding{}
			after.Report.Checks[0].Status = "healthy"
			tc.change(&after)
			diff, err := Compare(before, after)
			if err == nil || !strings.Contains(err.Error(), tc.want) || diff.Changed() {
				t.Fatalf("expected scope error %q without a diff, got %+v (%v)", tc.want, diff, err)
			}
		})
	}
}

func TestLegacySnapshotCompatibility(t *testing.T) {
	legacy := fixture()
	legacy.Version, legacy.Scope = legacyVersion, nil
	data, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "legacy.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	read, err := Read(path)
	if err != nil || read.Version != legacyVersion || len(read.Report.Findings) != 1 {
		t.Fatalf("legacy snapshot is no longer readable: %+v (%v)", read, err)
	}
	for _, pair := range [][2]Snapshot{{read, read}, {read, fixture()}, {fixture(), read}} {
		if _, err := Compare(pair[0], pair[1]); err == nil || !strings.Contains(err.Error(), "recapture with --cluster-id") {
			t.Fatalf("expected a legacy recapture error, got %v", err)
		}
	}
	demo := fixture()
	legacy.Report.Mode, demo.Report.Mode = "demo", "demo"
	demo.Scope = &Scope{}
	if diff, err := Compare(legacy, demo); err != nil || diff.Changed() {
		t.Fatalf("demo comparison should not need cluster provenance: %+v (%v)", diff, err)
	}
}

func TestCaptureScopeValidation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*Snapshot)
	}{
		{"missing scope", func(s *Snapshot) { s.Scope = nil }},
		{"missing cluster ID", func(s *Snapshot) { s.Scope.ClusterID = "" }},
		{"URL as cluster ID", func(s *Snapshot) { s.Scope.ClusterID = "https://server.example" }},
		{"long cluster ID", func(s *Snapshot) { s.Scope.ClusterID = strings.Repeat("x", 129) }},
		{"invalid DNS namespace", func(s *Snapshot) { s.Scope.DNSNamespace = "Invalid" }},
		{"demo with live scope", func(s *Snapshot) { s.Report.Mode = "demo" }},
		{"legacy with scope", func(s *Snapshot) { s.Version = legacyVersion }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := fixture()
			tc.change(&s)
			if err := s.validate(); err == nil {
				t.Fatal("invalid capture scope was accepted")
			}
		})
	}
}

func TestCaptureScopeRequiresExplicitSettings(t *testing.T) {
	for _, input := range []string{
		`{"cluster_id":"cluster-a","dns_namespace":""}`,
		`{"cluster_id":"cluster-a","cluster_scope":false}`,
		`{"cluster_id":"cluster-a","dns_namespace":"","cluster_scope":null}`,
		`{"cluster_id":"cluster-a","dns_namespace":"","cluster_scope":false,"unknown":true}`,
	} {
		var scope Scope
		if err := json.Unmarshal([]byte(input), &scope); err == nil {
			t.Errorf("accepted incomplete or unknown capture scope: %s", input)
		}
	}
}
