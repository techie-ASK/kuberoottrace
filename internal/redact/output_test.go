package redact

import "testing"

func TestSpreadsheetFormulaPrefixes(t *testing.T) {
	for _, input := range []string{"=1+1", "+1", "-1", "@a", "   =1", "\t=1", "\ufeff=1", "＝1", "＋1", "－1", "＠a"} {
		if output := Cell(input); output != "'"+input {
			t.Errorf("formula-like input %q was not neutralized: %q", input, output)
		}
	}
	if Cell("test") != "test" || Terminal("a\x1b\nb") != "a  b" {
		t.Fatal("safe output did not preserve printable text")
	}
}
