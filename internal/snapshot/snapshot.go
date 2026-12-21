package snapshot

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"

	"github.com/techie-ASK/kuberoottrace/internal/correlation"
	"github.com/techie-ASK/kuberoottrace/internal/diagnostics"
	"github.com/techie-ASK/kuberoottrace/internal/redact"
	"github.com/techie-ASK/kuberoottrace/internal/report"
	"k8s.io/apimachinery/pkg/util/validation"
)

const (
	legacyVersion           = 1
	version                 = 2
	comparisonSchemaVersion = 1
	maxSize                 = 16 << 20
)

type Snapshot struct {
	Version int           `json:"snapshot_version"`
	Scope   *Scope        `json:"scope,omitempty"`
	Report  report.Report `json:"report"`
}

// Scope records the operator-declared cluster identity and optional collection settings.
// The primary namespace is already stored in Report.Namespace.
type Scope struct {
	ClusterID    string `json:"cluster_id"`
	DNSNamespace string `json:"dns_namespace"`
	ClusterScope bool   `json:"cluster_scope"`
}

func (s *Scope) UnmarshalJSON(data []byte) error {
	var wire struct {
		ClusterID    string  `json:"cluster_id"`
		DNSNamespace *string `json:"dns_namespace"`
		ClusterScope *bool   `json:"cluster_scope"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&wire); err != nil {
		return err
	}
	if wire.DNSNamespace == nil || wire.ClusterScope == nil {
		return errors.New("snapshot scope must declare DNS namespace and cluster-wide check settings")
	}
	*s = Scope{ClusterID: wire.ClusterID, DNSNamespace: *wire.DNSNamespace, ClusterScope: *wire.ClusterScope}
	return nil
}

var clusterIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

func (s Scope) Validate(mode string) error {
	if mode == "demo" {
		if s != (Scope{}) {
			return errors.New("demo snapshots must have an empty scope")
		}
		return nil
	}
	if !clusterIDPattern.MatchString(s.ClusterID) {
		return errors.New("live snapshots require --cluster-id with 1 to 128 ASCII letters, digits, dots, underscores or hyphens, starting with a letter or digit")
	}
	if s.DNSNamespace != "" && len(validation.IsDNS1123Label(s.DNSNamespace)) != 0 {
		return errors.New("snapshot scope has an invalid DNS namespace")
	}
	return nil
}

func Save(path string, result report.Report, scope Scope) error {
	result.Summarize()
	snapshot := Snapshot{Version: version, Scope: &scope, Report: result}
	if err := snapshot.validate(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil || len(data)+1 > maxSize {
		return errors.New("snapshot exceeds the supported size or could not be encoded")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return errors.New("could not create a new snapshot file")
	}
	_, err = f.Write(append(data, '\n'))
	if err := errors.Join(err, f.Close()); err != nil {
		_ = os.Remove(path)
		return errors.New("could not write snapshot")
	}
	return nil
}

func Read(path string) (Snapshot, error) {
	var result Snapshot
	file, err := os.Open(path)
	if err != nil {
		return result, errors.New("could not open snapshot")
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxSize {
		return result, errors.New("snapshot must be a regular file within the size limit")
	}
	body := &io.LimitedReader{R: file, N: maxSize + 1}
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields()
	if decoder.Decode(&result) != nil || decoder.Decode(new(json.RawMessage)) != io.EOF || body.N == 0 {
		return Snapshot{}, errors.New("invalid snapshot JSON")
	}
	if err := result.validate(); err != nil {
		return Snapshot{}, err
	}
	return result, nil
}

func (s Snapshot) validate() error {
	if (s.Version != version && s.Version != legacyVersion) || s.Report.SchemaVersion != report.SchemaVersion {
		return errors.New("unsupported snapshot or report schema version")
	}
	if len(validation.IsDNS1123Label(s.Report.Namespace)) != 0 || (s.Report.Mode != "live" && s.Report.Mode != "demo") ||
		len(s.Report.Checks) == 0 || s.Report.Findings == nil {
		return errors.New("snapshot has invalid report metadata or missing coverage")
	}
	if s.Version == version {
		if s.Scope == nil {
			return errors.New("v2 snapshot is missing capture scope")
		}
		if err := s.Scope.Validate(s.Report.Mode); err != nil {
			return err
		}
	} else if s.Scope != nil {
		return errors.New("v1 snapshot must not declare capture scope")
	}
	checks := make(map[string]string, len(s.Report.Checks))
	for _, check := range s.Report.Checks {
		if len(validation.IsDNS1123Subdomain(check.RuleID)) != 0 || checks[check.RuleID] != "" {
			return errors.New("snapshot has invalid or duplicate rule identities")
		}
		switch check.Status {
		case "healthy", "unhealthy", "skipped", "unsupported", "permission-denied", "incomplete":
			checks[check.RuleID] = check.Status
		default:
			return errors.New("snapshot has an unknown coverage status")
		}
	}
	evidence := make(map[correlation.EvidenceRef]bool, len(s.Report.Findings))
	for _, finding := range s.Report.Findings {
		status := checks[finding.RuleID]
		if status == "" || status == "healthy" || status == "skipped" ||
			!validResource(finding.Resource) || finding.Confidence != "suspected" {
			return errors.New("snapshot finding has invalid evidence identity")
		}
		ref := correlation.EvidenceRef{RuleID: finding.RuleID, Resource: finding.Resource, Subject: finding.Subject, Evidence: finding.Evidence}
		if evidence[ref] {
			return errors.New("snapshot contains duplicate evidence identities")
		}
		evidence[ref] = true
	}
	for _, group := range s.Report.Correlations {
		if group.Confidence != "possible" || !evidence[group.PossibleCause] {
			return errors.New("snapshot correlation has invalid confidence or evidence")
		}
		for _, ref := range group.Evidence {
			if !evidence[ref] {
				return errors.New("snapshot correlation refers to missing evidence")
			}
		}
	}
	return nil
}

var kindName = regexp.MustCompile(`^[A-Z][A-Za-z0-9]{0,62}$`)

func validResource(r diagnostics.Resource) bool {
	return kindName.MatchString(r.Kind) && len(validation.IsDNS1123Subdomain(r.Name)) == 0 &&
		(r.Namespace == "" || len(validation.IsDNS1123Label(r.Namespace)) == 0)
}

type StatusChange struct {
	RuleID string `json:"rule_id"`
	Before string `json:"before"`
	After  string `json:"after"`
}

type Comparison struct {
	SchemaVersion     int                   `json:"schema_version"`
	Namespace         string                `json:"namespace"`
	NewEvidence       []diagnostics.Finding `json:"new_evidence"`
	NoLongerObserved  []diagnostics.Finding `json:"no_longer_observed"`
	CoverageUncertain []diagnostics.Finding `json:"coverage_uncertain"`
	StatusChanges     []StatusChange        `json:"status_changes"`
}

func Compare(before, after Snapshot) (Comparison, error) {
	if err := before.validate(); err != nil {
		return Comparison{}, err
	}
	if err := after.validate(); err != nil {
		return Comparison{}, err
	}
	if before.Report.Mode != after.Report.Mode {
		return Comparison{}, errors.New("snapshots have incompatible capture modes")
	}
	if before.Report.Mode == "live" && (before.Version == legacyVersion || after.Version == legacyVersion) {
		return Comparison{}, errors.New("cannot compare v1 live snapshots without capture scope; recapture with --cluster-id")
	}
	if before.Report.Namespace != after.Report.Namespace {
		return Comparison{}, errors.New("snapshot namespaces differ")
	}
	if before.Report.Mode == "live" {
		switch {
		case before.Scope.ClusterID != after.Scope.ClusterID:
			return Comparison{}, errors.New("snapshot cluster IDs differ")
		case before.Scope.DNSNamespace != after.Scope.DNSNamespace:
			return Comparison{}, errors.New("snapshot DNS namespaces differ")
		case before.Scope.ClusterScope != after.Scope.ClusterScope:
			return Comparison{}, errors.New("snapshot cluster-wide check settings differ")
		}
	}
	if len(before.Report.Checks) != len(after.Report.Checks) {
		return Comparison{}, errors.New("snapshots have incompatible rule sets")
	}
	result := Comparison{SchemaVersion: comparisonSchemaVersion, Namespace: after.Report.Namespace, NewEvidence: []diagnostics.Finding{},
		NoLongerObserved: []diagnostics.Finding{}, CoverageUncertain: []diagnostics.Finding{}, StatusChanges: []StatusChange{}}
	afterStatus := make(map[string]string, len(after.Report.Checks))
	for _, c := range after.Report.Checks {
		afterStatus[c.RuleID] = c.Status
	}
	for _, c := range before.Report.Checks {
		current, exists := afterStatus[c.RuleID]
		if !exists {
			return Comparison{}, errors.New("snapshots have incompatible rule sets")
		}
		if current != c.Status {
			result.StatusChanges = append(result.StatusChanges, StatusChange{RuleID: c.RuleID, Before: c.Status, After: current})
		}
	}
	oldFindings, newFindings := index(before.Report.Findings), index(after.Report.Findings)
	for key, item := range newFindings {
		if _, exists := oldFindings[key]; !exists {
			result.NewEvidence = append(result.NewEvidence, item)
		}
	}
	for key, item := range oldFindings {
		if _, exists := newFindings[key]; !exists {
			switch afterStatus[item.RuleID] {
			case "healthy", "unhealthy":
				result.NoLongerObserved = append(result.NoLongerObserved, item)
			default:
				result.CoverageUncertain = append(result.CoverageUncertain, item)
			}
		}
	}
	slices.SortFunc(result.StatusChanges, func(a, b StatusChange) int { return cmp.Compare(a.RuleID, b.RuleID) })
	for _, values := range [][]diagnostics.Finding{result.NewEvidence, result.NoLongerObserved, result.CoverageUncertain} {
		slices.SortFunc(values, func(a, b diagnostics.Finding) int {
			return cmp.Or(cmp.Compare(a.Resource.Namespace, b.Resource.Namespace), cmp.Compare(a.Resource.Kind, b.Resource.Kind),
				cmp.Compare(a.Resource.Name, b.Resource.Name), cmp.Compare(a.RuleID, b.RuleID),
				cmp.Compare(a.Subject, b.Subject), cmp.Compare(a.Evidence, b.Evidence))
		})
	}
	return result, nil
}

type evidenceKey struct {
	resource                diagnostics.Resource
	rule, subject, evidence string
}

func index(findings []diagnostics.Finding) map[evidenceKey]diagnostics.Finding {
	byEvidence := make(map[evidenceKey]diagnostics.Finding, len(findings))
	for _, f := range findings {
		key := evidenceKey{resource: f.Resource, rule: f.RuleID, subject: f.Subject, evidence: f.Evidence}
		byEvidence[key] = f
	}
	return byEvidence
}

func (c Comparison) Changed() bool {
	return len(c.NewEvidence)+len(c.NoLongerObserved)+len(c.CoverageUncertain)+len(c.StatusChanges) > 0
}

func WriteComparison(w io.Writer, format string, c Comparison) error {
	if format == "json" {
		encoder := json.NewEncoder(w)
		encoder.SetIndent("", "  ")
		return encoder.Encode(c)
	}
	if format != "text" {
		return errors.New("comparison output must be text or json")
	}
	if _, err := fmt.Fprintf(w, "KubeRootTrace snapshot comparison, namespace %q\n", c.Namespace); err != nil {
		return err
	}
	for _, change := range c.StatusChanges {
		if _, err := fmt.Fprintf(w, "  Check %s: %s → %s\n", change.RuleID, change.Before, change.After); err != nil {
			return err
		}
	}
	for _, section := range []struct {
		label string
		items []diagnostics.Finding
	}{{"New evidence", c.NewEvidence}, {"No longer observed", c.NoLongerObserved}, {"Coverage uncertain", c.CoverageUncertain}} {
		if _, err := fmt.Fprintf(w, "%s (%d)\n", section.label, len(section.items)); err != nil {
			return err
		}
		for _, item := range section.items {
			if _, err := fmt.Fprintf(w, "  %s %s %q/%q %s\n", item.RuleID, redact.Terminal(item.Resource.Kind),
				item.Resource.Namespace, item.Resource.Name, redact.Terminal(item.Evidence)); err != nil {
				return err
			}
		}
	}
	return nil
}
