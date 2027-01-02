package check

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/arnelkujevic/leftlane/internal/settings"
)

func write(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestSuiteVerdicts(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("LIMIT_DEADLINE", "")
	t.Setenv("LEFTLANE_TIMINGS", "must not leak")
	for name, script := range map[string]string{
		"agents": "echo WRONG >launched",
		"drill":  `[ "$1" = "/fixture/cli" ] && echo 'ok    drill cli argument' || { echo drill-missing; exit 1; }`,
		"land":   `[ "$1" = "/fixture/cli" ] && echo 'ok    land cli argument' || { echo land-missing; exit 1; }`,
		"stop":   "echo nothing",
		"verify": "exit 2",
		"upkeep": "echo ok; exec sleep 10",
		"policy": `[ "$1" = "/fixture/cli" ] && [ -z "$LEFTLANE_TIMINGS" ] && echo ok`,
		"extra":  "echo ok; echo ok",
	} {
		write(t, "tests/"+name+".test.sh", script)
	}
	names, err := suites()
	if err != nil || strings.Join(names, ",") != "drill,extra,land,policy,stop,upkeep,verify" {
		t.Fatalf("manifest %v: %v", names, err)
	}
	timing := t.TempDir()
	log := filepath.Join(timing, "suites.tsv")
	write(t, log, "")
	var out bytes.Buffer
	if run(names, 1, "/fixture/cli", root, timing, &out) == nil {
		t.Fatal("failed suites passed")
	}
	if _, err := os.Stat("launched"); !os.IsNotExist(err) {
		t.Fatal("ran live agents")
	}
	var red []string
	for _, line := range strings.Split(out.String(), "\n") {
		if strings.HasSuffix(line, ".test.sh is red") {
			red = append(red, strings.SplitN(line, ".", 2)[0])
		}
	}
	if strings.Join(red, ",") != "stop,upkeep,verify" || !strings.Contains(out.String(), "ok    drill cli argument\n") || !strings.Contains(out.String(), "ok    land cli argument\n") {
		t.Fatal(out.String())
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(rows) != len(names) {
		t.Fatal(string(data))
	}
	for i, want := range []string{"0,1", "0,2", "0,1", "0,1", "0,0", "124,1", "2,0"} {
		fields := strings.Split(rows[i], "\t")
		if len(fields) != 7 || fields[0] != names[i] || strings.Join(fields[4:6], ",") != want || fields[6] != "1" {
			t.Errorf("unexpected timing row %s", rows[i])
		}
	}
}

func TestMigratedStopAndPolicyAreNotRequiredAsShellSuites(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, name := range []string{"verify", "land", "upkeep"} {
		write(t, "tests/"+name+".test.sh", "echo ok")
	}
	names, err := suites()
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(names, "stop") || slices.Contains(names, "policy") {
		t.Fatalf("migrated shell suites are still required: %v", names)
	}
}

func TestGreen(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("LIMIT_DEADLINE", "")
	timing := t.TempDir()
	write(t, filepath.Join(timing, "suites.tsv"), "")
	write(t, "tests/verify.test.sh", `test -d "$LEFTLANE_TIMINGS" && echo ok`)
	var out bytes.Buffer
	if err := run([]string{"verify"}, 5, "", t.TempDir(), timing, &out); err != nil || out.String() != "ok\n" {
		t.Fatalf("%v: %s", err, out.String())
	}
}

func TestPreflight(t *testing.T) {
	t.Chdir(t.TempDir())
	old := SourceID
	t.Cleanup(func() { SourceID = old })
	SourceID = "before"
	write(t, "tests/verify.test.sh", "echo WRONG >launched")
	for id, want := range map[string]string{"after": "stale executable", "before": "invalid suite timeout"} {
		var out bytes.Buffer
		if err := Run(id, settings.Config{}, &out); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("expected %s, got %v", want, err)
		}
	}
	if _, err := os.Stat("launched"); !os.IsNotExist(err) {
		t.Fatal("ran suites after failed preflight")
	}
}
