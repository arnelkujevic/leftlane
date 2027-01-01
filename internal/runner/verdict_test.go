package runner

import "testing"

func TestParseReviewVerdictRequiresStructuredFindings(t *testing.T) {
	valid := []byte(`{"findings":[{"severity":"important","path":"internal/runner/verdict.go","line":12,"message":"reject prose reviews"},{"severity":"nit","message":"rename helper"}]}`)
	verdict, err := ParseReviewVerdict(valid)
	if err != nil {
		t.Fatal(err)
	}
	if len(verdict.Findings) != 2 || verdict.Findings[0].Severity != "important" || verdict.Findings[0].Line != 12 {
		t.Fatalf("parsed verdict = %+v", verdict)
	}

	clean, err := ParseReviewVerdict([]byte(`{"findings":[]}`))
	if err != nil || len(clean.Findings) != 0 {
		t.Fatalf("empty findings verdict = %+v, %v", clean, err)
	}
}

func TestParseReviewVerdictRejectsUntrustedOrAmbiguousOutput(t *testing.T) {
	for _, tc := range []struct {
		name string
		data string
	}{
		{name: "prose", data: "No findings. Looks good."},
		{name: "malformed JSON", data: `{"findings":`},
		{name: "missing findings", data: `{}`},
		{name: "null findings", data: `{"findings":null}`},
		{name: "unknown field", data: `{"summary":"clean","findings":[]}`},
		{name: "duplicate findings can downgrade an important verdict", data: `{"findings":[{"severity":"important","message":"must fix"}],"findings":[]}`},
		{name: "duplicate severity can downgrade a finding", data: `{"findings":[{"severity":"important","severity":"nit","message":"must fix"}]}`},
		{name: "case-insensitive duplicate findings can downgrade an important verdict", data: `{"findings":[{"severity":"important","message":"must fix"}],"FINDINGS":[]}`},
		{name: "case-insensitive duplicate severity can downgrade a finding", data: `{"findings":[{"severity":"important","SEVERITY":"nit","message":"must fix"}]}`},
		{name: "Unicode case-fold duplicate findings can downgrade an important verdict", data: `{"findings":[{"severity":"important","message":"must fix"}],"findingſ":[]}`},
		{name: "Unicode case-fold duplicate severity can downgrade a finding", data: `{"findings":[{"severity":"important","ſeverity":"nit","message":"must fix"}]}`},
		{name: "unknown severity", data: `{"findings":[{"severity":"maybe","message":"check"}]}`},
		{name: "empty message", data: `{"findings":[{"severity":"important","message":"  "}]}`},
		{name: "negative line", data: `{"findings":[{"severity":"important","line":-1,"message":"check"}]}`},
		{name: "trailing document", data: `{"findings":[]} {"findings":[]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseReviewVerdict([]byte(tc.data)); err == nil {
				t.Fatalf("ParseReviewVerdict(%q) accepted invalid output", tc.data)
			}
		})
	}
}

func TestFormatImportantFindingsKeepsUniqueImportantText(t *testing.T) {
	findings := []ReviewFinding{
		{Severity: "important", Path: "fee.sh", Line: 12, Message: "  rounds down\nFails on 1.5  "},
		{Severity: "important", Path: "fee.sh", Line: 12, Message: "rounds down\nFails on 1.5"},
		{Severity: "nit", Path: "fee.sh", Line: 40, Message: "minor style note"},
		{Severity: "important", Path: "fee.sh", Line: 20, Message: "crashes\nExits 1"},
		{Severity: "important", Path: "fee.sh", Line: 12, Message: "negative input crashes"},
	}
	want := "fee.sh:12: rounds down\nFails on 1.5\n\nfee.sh:20: crashes\nExits 1\n\nfee.sh:12: negative input crashes"
	if got := FormatImportantFindings(findings); got != want {
		t.Fatalf("formatted findings = %q, want %q", got, want)
	}
}
