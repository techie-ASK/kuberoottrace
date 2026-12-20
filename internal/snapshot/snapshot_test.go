package snapshot

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/techie-ASK/kuberoottrace/internal/correlation"
	"github.com/techie-ASK/kuberoottrace/internal/diagnostics"
	"github.com/techie-ASK/kuberoottrace/internal/report"
)

func fixture() Snapshot {
	return Snapshot{Version: version, Report: report.Report{SchemaVersion: report.SchemaVersion, Mode: "live", Namespace: "test",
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
	if err := Save(path, original.Report); err != nil {
		t.Fatal(err)
	}
	if err := Save(path, original.Report); err == nil {
		t.Fatal("existing snapshot was overwritten")
	}
	s, err := Read(path)
	if err != nil || len(s.Report.Findings) != 1 || s.Report.Findings[0] != original.Report.Findings[0] {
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
	if err != nil || !comparison.Changed() || len(comparison.CoverageUncertain) != 1 ||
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
