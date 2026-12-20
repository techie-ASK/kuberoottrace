package redact

import (
	"strings"
	"unicode"
)

// Terminal prevents text from carrying terminal control or formatting sequences.
func Terminal(value string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return ' '
		}
		return r
	}, value)
}

// Cell keeps a spreadsheet importer from interpreting formula-like strings.
func Cell(value string) string {
	trimmed := strings.TrimLeftFunc(value, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r) || unicode.Is(unicode.Cf, r)
	})
	if trimmed != value || strings.HasPrefix(trimmed, "=") || strings.HasPrefix(trimmed, "+") ||
		strings.HasPrefix(trimmed, "-") || strings.HasPrefix(trimmed, "@") ||
		strings.HasPrefix(trimmed, "＝") || strings.HasPrefix(trimmed, "＋") ||
		strings.HasPrefix(trimmed, "－") || strings.HasPrefix(trimmed, "＠") {
		return "'" + value
	}
	return value
}
