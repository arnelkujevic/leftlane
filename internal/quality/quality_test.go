package quality

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const listedGitCommand = "internal/cli/work.go#work#call#1#4324655151e6b24265b886c4faef3d12df74354e9696dc49454f912bc8eb957b"

func TestExecCommandRequiresListedLegacySite(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "internal/cli/work.go", "package cli\nimport \"os/exec\"\nfunc work() { _ = exec.Command(\"git\") }\n")
	writeFile(t, root, execExceptionsPath, "")
	paths := strings.NewReader("internal/cli/work.go\x00")
	if err := CheckExecCommands(paths, root, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "internal/cli/work.go#work#call#1#") {
		t.Fatalf("expected the new call site to fail, got %v", err)
	}
	writeFile(t, root, execExceptionsPath, listedGitCommand+"\n")
	if err := CheckExecCommands(strings.NewReader("internal/cli/work.go\x00"), root, &bytes.Buffer{}); err != nil {
		t.Fatalf("listed legacy call failed: %v", err)
	}
}

func TestExecCommandRejectsAdditionalSiteInLegacyFunction(t *testing.T) {
	root := t.TempDir()
	source := "package cli\nimport \"os/exec\"\nfunc work() { _ = exec.Command(\"git\"); _ = exec.Command(\"git\") }\n"
	writeFile(t, root, "internal/cli/work.go", source)
	writeFile(t, root, execExceptionsPath, listedGitCommand+"\n")
	err := CheckExecCommands(strings.NewReader("internal/cli/work.go\x00"), root, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "internal/cli/work.go#work#call#2#") {
		t.Fatalf("expected the additional call site to fail, got %v", err)
	}
}

func TestExecCommandRejectsFunctionValueEscape(t *testing.T) {
	root := t.TempDir()
	source := "package cli\nimport \"os/exec\"\nvar launch = exec.Command\nfunc work() { _ = launch(\"sh\", \"-c\", \"true\") }\n"
	writeFile(t, root, "internal/cli/work.go", source)
	writeFile(t, root, execExceptionsPath, "")
	err := CheckExecCommands(strings.NewReader("internal/cli/work.go\x00"), root, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "exec.Command function value") {
		t.Fatalf("expected exec.Command function value to fail, got %v", err)
	}
}

func TestExecCommandDotImportRequiresListedSite(t *testing.T) {
	root := t.TempDir()
	source := "package cli\nimport . \"os/exec\"\nfunc work() { _ = Command(\"git\") }\n"
	writeFile(t, root, "internal/cli/work.go", source)
	writeFile(t, root, execExceptionsPath, "")
	err := CheckExecCommands(strings.NewReader("internal/cli/work.go\x00"), root, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "internal/cli/work.go#work#call#1#") {
		t.Fatalf("expected the dot-imported command to fail, got %v", err)
	}
}

func TestExecCommandExceptionBindsInvocation(t *testing.T) {
	root := t.TempDir()
	path := "internal/cli/work.go"
	writeFile(t, root, path, "package cli\nimport \"os/exec\"\nfunc work() { _ = exec.Command(\"git\") }\n")
	sites, err := collectCommandSites(root, []string{path})
	if err != nil || len(sites) != 1 {
		t.Fatalf("expected one command site, got %v, %v", sites, err)
	}
	writeFile(t, root, execExceptionsPath, sites[0]+"\n")
	if err := CheckExecCommands(strings.NewReader(path+"\x00"), root, &bytes.Buffer{}); err != nil {
		t.Fatalf("unchanged listed command failed: %v", err)
	}
	writeFile(t, root, path, "package cli\nimport \"os/exec\"\nfunc work() { _ = exec.Command(\"sh\", \"-c\", \"true\") }\n")
	err = CheckExecCommands(strings.NewReader(path+"\x00"), root, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "unlisted exec.Command:") {
		t.Fatalf("expected a changed command at an exception site to fail, got %v", err)
	}
}

func TestFileSizesSkipsAssetsAndRejectsLargeTrackedFiles(t *testing.T) {
	root := t.TempDir()
	large := bytes.Repeat([]byte("x"), maxTrackedFileBytes+1)
	writeFile(t, root, "large.bin", string(large))
	writeFile(t, root, "assets/large.svg", string(large))
	err := CheckFileSizes(strings.NewReader("large.bin\x00assets/large.svg\x00"), root, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "large.bin") {
		t.Fatalf("expected large tracked file to fail, got %v", err)
	}
	if err := CheckFileSizes(strings.NewReader("assets/large.svg\x00"), root, &bytes.Buffer{}); err != nil {
		t.Fatalf("large asset should be allowed: %v", err)
	}
}

func TestDeadcodeAllowsBaselineShrinkAndRejectsNewFunction(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, deadcodeBaselinePath, "example.old\nexample.older\n")
	var output bytes.Buffer
	if err := CheckDeadcode(strings.NewReader("example.old\n"), root, &output); err != nil {
		t.Fatalf("shrinking baseline failed: %v", err)
	}
	if !strings.Contains(output.String(), "1 remaining functions from a 2-function baseline") {
		t.Fatalf("unexpected result: %s", output.String())
	}
	if err := CheckDeadcode(strings.NewReader("example.new\n"), root, &bytes.Buffer{}); err == nil {
		t.Fatal("new dead function passed the baseline")
	}
}

func TestProtectedBaselinesCannotGrow(t *testing.T) {
	root, base := t.TempDir(), t.TempDir()
	writeFile(t, root, ".golangci.yml", testLintConfig(15, 80, 500))
	writeFile(t, base, ".golangci.yml", testLintConfig(15, 80, 500))
	writeFile(t, base, deadcodeBaselinePath, "example.old\n")
	writeFile(t, root, deadcodeBaselinePath, "example.new\nexample.old\n")
	writeFile(t, base, execExceptionsPath, "internal/cli/work.go#work#1\n")
	writeFile(t, root, execExceptionsPath, "internal/cli/work.go#work#1\n")
	err := CheckProtected(base, root, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "added protected entry: example.new") {
		t.Fatalf("expected baseline growth to fail, got %v", err)
	}
}

func TestProtectedCommandExceptionsCannotGrow(t *testing.T) {
	root, base := t.TempDir(), t.TempDir()
	writeFile(t, root, ".golangci.yml", testLintConfig(15, 80, 500))
	writeFile(t, base, ".golangci.yml", testLintConfig(15, 80, 500))
	writeFile(t, root, execExceptionsPath, "internal/cli/work.go#work#1\ninternal/cli/work.go#work#2\n")
	writeFile(t, base, execExceptionsPath, "internal/cli/work.go#work#1\n")
	err := CheckProtected(base, root, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "exec-command-exceptions.txt added protected entry") {
		t.Fatalf("expected exception growth to fail, got %v", err)
	}
}

func TestProtectedConfigRejectsLoosenedThreshold(t *testing.T) {
	root, base := t.TempDir(), t.TempDir()
	writeFile(t, root, ".golangci.yml", testLintConfig(16, 80, 500))
	writeFile(t, base, ".golangci.yml", testLintConfig(15, 80, 500))
	err := CheckProtected(base, root, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "gocyclo min-complexity must be at most 15") {
		t.Fatalf("expected loosened threshold to fail, got %v", err)
	}
}

func testLintConfig(complexity, function, file int) string {
	return fmt.Sprintf("version: \"2\"\nlinters:\n  default: none\n  enable:\n    - errcheck\n    - staticcheck\n    - unused\n    - exhaustive\n    - gochecksumtype\n    - gocyclo\n    - funlen\n    - dupl\n    - revive\n    - nolintlint\n  settings:\n    funlen:\n      lines: %d\n    gocyclo:\n      min-complexity: %d\n    nolintlint:\n      require-explanation: true\n      require-specific: true\n    revive:\n      rules:\n        - name: file-length-limit\n          arguments:\n            - max: %d\n", function, complexity, file)
}

func writeFile(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
