package report

import (
	"archive/zip"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"fmt"
	"html/template"
	"io"
	"maps"
	"slices"
	"strconv"
	"unicode/utf16"

	"github.com/techie-ASK/kuberoottrace/internal/redact"
)

var htmlReport = template.Must(template.New("report").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>KubeRootTrace report</title>
<style>body{font:1rem system-ui,sans-serif;max-width:80rem;padding:1rem;margin:auto}table{border-collapse:collapse}th,td{padding:.5rem;border:1px solid #aaa;text-align:left;vertical-align:top}code{overflow-wrap:anywhere}</style>
</head><body><h1>KubeRootTrace</h1><p>{{.Mode}} report for namespace <code>{{.Namespace}}</code></p>
<p>{{len .Findings}} finding(s), {{len .Checks}} check(s)</p>
<ul>{{range $name,$count := .Summary.BySeverity}}<li>{{$name}}: {{$count}}</li>{{end}}</ul>
<h2>Check coverage</h2><table><tr><th>Rule</th><th>Status</th><th>Note</th></tr>
{{range .Checks}}<tr><td><code>{{.RuleID}}</code></td><td>{{.Status}}</td><td>{{.Note}}</td></tr>{{end}}</table>
<h2>Findings</h2>{{range .Findings}}<article><h3>{{.Severity}} · {{.Resource.Kind}} {{.Resource.Namespace}}/{{.Resource.Name}}</h3>
<p><code>{{.RuleID}} {{.Subject}}</code></p><p>Evidence: {{.Evidence}}</p>
<p>Probable cause ({{.Confidence}}): {{.ProbableCause}}</p><p>Next step: {{.Recommendation}}</p></article>{{else}}<p>No findings recorded.</p>{{end}}
{{if .Correlations}}<h2>Possible contributing issues</h2>{{range .Correlations}}<article>
<h3>{{.PossibleCause.RuleID}} · {{.PossibleCause.Resource.Name}}</h3>
<ul>{{range .Links}}<li>{{.Kind}}: {{.From.Kind}} {{.From.Name}} to {{.To.Kind}} {{.To.Name}}</li>{{end}}</ul>
</article>{{end}}{{end}}</body></html>`))

func rows(report Report) [][]string {
	result := [][]string{{"record", "rule", "status", "severity", "kind", "namespace", "name", "subject",
		"evidence_or_note", "probable_cause", "confidence", "recommendation"}}
	for _, key := range slices.Sorted(maps.Keys(report.Summary.BySeverity)) {
		result = append(result, []string{"summary", "", "", key, "", report.Namespace, "", "",
			strconv.Itoa(report.Summary.BySeverity[key]), "", "", ""})
	}
	for _, check := range report.Checks {
		result = append(result, []string{"check", check.RuleID, check.Status, "", "", report.Namespace, "", "",
			check.Note, "", "", ""})
	}
	for _, f := range report.Findings {
		result = append(result, []string{"finding", f.RuleID, "", f.Severity, f.Resource.Kind, f.Resource.Namespace,
			f.Resource.Name, f.Subject, f.Evidence, f.ProbableCause, f.Confidence, f.Recommendation})
	}
	for _, row := range result {
		for index := range row {
			row[index] = redact.Cell(row[index])
		}
	}
	return result
}

func writeCSV(w io.Writer, report Report) error {
	return csv.NewWriter(w).WriteAll(rows(report))
}

func writeXLSX(w io.Writer, table [][]string) (err error) {
	if len(table) > 1048576 {
		return errors.New("report exceeds the XLSX worksheet row limit")
	}
	book := zip.NewWriter(w)
	defer func() { err = errors.Join(err, book.Close()) }()
	for _, entry := range []struct{ name, body string }{
		{"[Content_Types].xml", `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>`},
		{"_rels/.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
		{"xl/workbook.xml", `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Diagnostics" sheetId="1" r:id="rId1"/></sheets></workbook>`},
		{"xl/_rels/workbook.xml.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`},
	} {
		part, err := book.Create(entry.name)
		if err != nil {
			return err
		}
		if _, err := io.WriteString(part, entry.body); err != nil {
			return err
		}
	}
	sheet, err := book.Create("xl/worksheets/sheet1.xml")
	if err != nil {
		return err
	}
	return writeSheet(sheet, table)
}

func writeSheet(w io.Writer, table [][]string) error {
	if _, err := io.WriteString(w, `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`); err != nil {
		return err
	}
	for index, row := range table {
		n := index + 1
		if _, err := fmt.Fprintf(w, `<row r="%d">`, n); err != nil {
			return err
		}
		for column, value := range row {
			if len(utf16.Encode([]rune(value))) > 32767 {
				return errors.New("report cell exceeds the XLSX text limit")
			}
			if _, err := fmt.Fprintf(w, `<c r="%c%d" t="inlineStr"><is><t xml:space="preserve">`, 'A'+column, n); err != nil {
				return err
			}
			if err := xml.EscapeText(w, []byte(value)); err != nil {
				return err
			}
			if _, err := io.WriteString(w, "</t></is></c>"); err != nil {
				return err
			}
		}
		if _, err := io.WriteString(w, "</row>"); err != nil {
			return err
		}
	}
	_, err := io.WriteString(w, "</sheetData></worksheet>")
	return err
}
