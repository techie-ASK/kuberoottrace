package report

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"io"
	"strings"
	"testing"

	"github.com/techie-ASK/kuberoottrace/internal/diagnostics"
)

func TestReportExportsEscapeUntrustedContent(t *testing.T) {
	report := Report{SchemaVersion: SchemaVersion, Mode: "offline", Namespace: "test",
		Result: diagnostics.Result{
			Checks: []diagnostics.Check{{RuleID: "probe", Status: "permission-denied", Note: "synthetic"}},
			Findings: []diagnostics.Finding{{
				RuleID: "probe", Severity: "warning", Resource: diagnostics.Resource{Kind: "Pod", Name: "api", Namespace: "test"},
				Evidence: "=1+1", ProbableCause: "<script>fixture</script>", Confidence: "suspected", Recommendation: "\x1b[31mfixture",
			}},
		}}
	var out bytes.Buffer
	if err := Write(&out, "html", report); err != nil || strings.Contains(out.String(), "<script>") ||
		!strings.Contains(out.String(), "&lt;script&gt;") || !strings.Contains(out.String(), "permission-denied") {
		t.Fatalf("unexpected HTML: %v %q", err, out.String())
	}
	out.Reset()
	if err := Write(&out, "text", report); err != nil || strings.Contains(out.String(), "\x1b") {
		t.Fatalf("unexpected text: %v %q", err, out.String())
	}
	out.Reset()
	if err := Write(&out, "csv", report); err != nil {
		t.Fatal(err)
	}
	read, err := csv.NewReader(&out).ReadAll()
	if err != nil || len(read) != 4 || read[3][8] != "'=1+1" || read[2][2] != "permission-denied" {
		t.Fatalf("unexpected CSV: %v %+v", err, read)
	}
	var previous []byte
	for range 2 {
		out.Reset()
		if err := Write(&out, "xlsx", report); err != nil {
			t.Fatal(err)
		}
		if previous != nil && !bytes.Equal(previous, out.Bytes()) {
			t.Fatal("identical XLSX reports produced different bytes")
		}
		previous = bytes.Clone(out.Bytes())
		workbook, err := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
		if err != nil || len(workbook.File) != 5 {
			t.Fatalf("invalid workbook: %v", err)
		}
		part, err := workbook.Open("xl/worksheets/sheet1.xml")
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(part)
		part.Close()
		if err != nil || !strings.Contains(string(raw), `t="inlineStr"`) || strings.Contains(string(raw), "<f>") {
			t.Fatalf("invalid workbook rows: %v %q", err, raw)
		}
		var parsed struct {
			Rows []struct {
				Cells []struct {
					Text string `xml:"is>t"`
				} `xml:"c"`
			} `xml:"sheetData>row"`
		}
		if err := xml.Unmarshal(raw, &parsed); err != nil || len(parsed.Rows) != 4 || parsed.Rows[3].Cells[8].Text != "'=1+1" {
			t.Fatalf("invalid worksheet cells: %v %+v", err, parsed)
		}
	}
}
