package report

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/techie-ASK/kuberoottrace/internal/correlation"
	"github.com/techie-ASK/kuberoottrace/internal/diagnostics"
	"github.com/techie-ASK/kuberoottrace/internal/redact"
)

const SchemaVersion = 1

type Report struct {
	SchemaVersion int    `json:"schema_version"`
	Mode          string `json:"mode"`
	Namespace     string `json:"namespace"`
	diagnostics.Result
	Correlations []correlation.Group `json:"correlations"`
	Summary      Summary             `json:"summary"`
}

type Summary struct {
	BySeverity map[string]int `json:"findings_by_severity"`
	ByStatus   map[string]int `json:"checks_by_status"`
}

func (r *Report) Summarize() {
	r.Summary = Summary{BySeverity: make(map[string]int), ByStatus: make(map[string]int)}
	for _, f := range r.Findings {
		r.Summary.BySeverity[f.Severity]++
	}
	for _, c := range r.Checks {
		r.Summary.ByStatus[c.Status]++
	}
}

func (r Report) ExitCode() int {
	for _, check := range r.Checks {
		if check.Status != "healthy" && check.Status != "unhealthy" && check.Status != "skipped" {
			return 2
		}
	}
	if len(r.Findings) != 0 {
		return 1
	}
	return 0
}

func Write(w io.Writer, format string, report Report) error {
	report.Summarize()
	switch format {
	case "json":
		encoder := json.NewEncoder(w)
		encoder.SetIndent("", "  ")
		return encoder.Encode(report)
	case "csv":
		return writeCSV(w, report)
	case "html":
		return htmlReport.Execute(w, report)
	case "xlsx":
		return writeXLSX(w, rows(report))
	case "text":
		return writeText(w, report)
	default:
		return errors.New("unsupported report format")
	}
}

func writeText(w io.Writer, report Report) error {
	var out strings.Builder
	fmt.Fprintf(&out, "KubeRootTrace (%s), namespace %q\n", redact.Terminal(report.Mode), report.Namespace)
	for _, check := range report.Checks {
		fmt.Fprintf(&out, "  %s: %s", redact.Terminal(check.RuleID), redact.Terminal(check.Status))
		if check.Note != "" {
			fmt.Fprintf(&out, " (%s)", redact.Terminal(check.Note))
		}
		out.WriteByte('\n')
	}
	for _, finding := range report.Findings {
		fmt.Fprintf(&out, "\n[%s] %s %s/%s %s (%s)\n", redact.Terminal(finding.Severity), redact.Terminal(finding.Resource.Kind),
			redact.Terminal(finding.Resource.Namespace), redact.Terminal(finding.Resource.Name), redact.Terminal(finding.Subject), redact.Terminal(finding.RuleID))
		fmt.Fprintf(&out, "  Evidence: %s\n  Probable cause (%s): %s\n  Next step: %s\n",
			redact.Terminal(finding.Evidence), redact.Terminal(finding.Confidence),
			redact.Terminal(finding.ProbableCause), redact.Terminal(finding.Recommendation))
	}
	for _, group := range report.Correlations {
		root := group.PossibleCause
		fmt.Fprintf(&out, "\nPossible contributing issue (%s) %s %q/%q [%s]\n",
			redact.Terminal(group.Confidence), redact.Terminal(root.Resource.Kind), root.Resource.Namespace, root.Resource.Name, redact.Terminal(root.RuleID))
		for _, resource := range group.Affected {
			fmt.Fprintf(&out, "  Related finding on %s %q/%q\n", redact.Terminal(resource.Kind), resource.Namespace, resource.Name)
		}
		for _, link := range group.Links {
			fmt.Fprintf(&out, "  Evidence link %s: %s %q/%q to %s %q/%q\n", redact.Terminal(link.Kind),
				redact.Terminal(link.From.Kind), link.From.Namespace, link.From.Name, redact.Terminal(link.To.Kind), link.To.Namespace, link.To.Name)
		}
	}
	fmt.Fprintf(&out, "\n%d finding(s), %d check(s)\n", len(report.Findings), len(report.Checks))
	for _, severity := range slices.Sorted(maps.Keys(report.Summary.BySeverity)) {
		fmt.Fprintf(&out, "  %s: %d\n", redact.Terminal(severity), report.Summary.BySeverity[severity])
	}
	_, err := io.WriteString(w, out.String())
	return err
}
