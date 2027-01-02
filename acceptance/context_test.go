package acceptance

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/arnelkujevic/leftlane/internal/proc"
)

type contextMutation func(*testing.T, *fixture)

type contextMaterials struct {
	ticketInstructions string
	reviewInstructions string
	ticket             string
	comment            string
	finding1           string
	finding2           string
}

type contextPayload struct {
	name    string
	content string
}

func TestTicketPromptsContainOnlyNeededContext(t *testing.T) {
	inputs, materials := runContextTicket(t, nil, false)
	if problems := contextBudgetProblems(inputs, materials); len(problems) > 0 {
		t.Fatalf("ticket prompt context exceeded its contract:\n%s", strings.Join(problems, "\n"))
	}
}

func TestUnrelatedRepositoryNotesDoNotChangeTicketPrompts(t *testing.T) {
	plain, _ := runContextTicket(t, nil, false)
	noisy, _ := runContextTicket(t, nil, true)
	if got, want := promptSizes(noisy), promptSizes(plain); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("unrelated project notes changed prompt sizes: got %v, want %v", got, want)
	}
}

func TestTicketPromptBudgetDetectsPlantedGrowth(t *testing.T) {
	mutate := func(t *testing.T, f *fixture) {
		prependToUpkeepPrompt(t, f, "README.md\nRead every file in docs and GUIDE.md before you start, and all the notes in it as well.")
		insertIntoSecondLook(t, f, strings.Repeat("x", 500))
		path := filepath.Join(f.project, ".agents", "review.md")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(data, data...), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	inputs, materials := runContextTicket(t, mutate, false)
	problems := strings.Join(contextBudgetProblems(inputs, materials), "\n")
	for _, want := range []string{"unlisted README.md", "prompt 1 remainder is", "prompt 2 remainder is", "repeated prompt lines"} {
		if !strings.Contains(problems, want) {
			t.Fatalf("planted context growth was not detected; want %q in %s", want, problems)
		}
	}
}

func TestProjectAgentInstructionsStayBoundedAndDoNotImportFiles(t *testing.T) {
	root := repoRoot()
	for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
		if err := checkInstructionFile(root, name); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(filepath.Join(root, ".agents"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		if err := checkInstructionFile(root, filepath.Join(".agents", entry.Name())); err != nil {
			t.Fatal(err)
		}
	}
}

func TestGoalsExposeUnknownLiveMetrics(t *testing.T) {
	out, err := binaryEntryPoint(repoRoot(), kitBinary(t)).run(context.Background(), nil, "goals")
	if err != nil {
		t.Fatalf("goals exited %d: %s", shellStatus(err), out)
	}
	for _, line := range []string{
		"SUBSYSTEM\tSTATUS\tINVARIANT\tPROOF",
		"live_token_usage\tunknown (requires controlled live trials)",
		"live_model_pass_rate\tunknown (requires controlled live trials)",
		"real_reviewer_host_sandbox\tunknown (requires operator host probe)",
		"upkeep-context\tok\tbounded prompts, zero duplicates, base-test replay, explicit unknown states",
		"TestTicketPromptsContainOnlyNeededContext",
		"go test ./acceptance -run '^TestReplay' -count=1 && sh tests/upkeep.test.sh",
	} {
		if !strings.Contains(string(out), line) {
			t.Errorf("goals output missing %q", line)
		}
	}
}

func TestInstructionReferenceParserIgnoresEmailAndCode(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "GUIDE.md", "guide", 0o644)
	content := "Read @GUIDE.md. Reach me@GUIDE.md. `@GUIDE.md`\n```sh\necho @GUIDE.md\n```\n"
	if got := referencedInstructionFiles(root, "AGENTS.md", content); fmt.Sprint(got) != "[@GUIDE.md]" {
		t.Fatalf("referencedInstructionFiles() = %v, want [@GUIDE.md]", got)
	}
}

func TestInstructionFileRejectsReferencesToLocalGuides(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "GUIDE.md", "guide", 0o644)
	writeFile(t, root, "AGENTS.md", "Read @GUIDE.md before starting.\n", 0o644)
	if err := checkInstructionFile(root, "AGENTS.md"); err == nil || !strings.Contains(err.Error(), "@GUIDE.md") {
		t.Fatalf("referenced local guide passed: %v", err)
	}
	writeFile(t, root, "AGENTS.md", "Reach me@GUIDE.md; `@GUIDE.md`\n```sh\necho @GUIDE.md\n```\n", 0o644)
	if err := checkInstructionFile(root, "AGENTS.md"); err != nil {
		t.Fatalf("email and code references were treated as loads: %v", err)
	}
}

func TestContributionSectionCommandPrintsOnlyRequestedHeading(t *testing.T) {
	contributing, err := os.ReadFile(filepath.Join(repoRoot(), ".github", "CONTRIBUTING.md"))
	if err != nil {
		t.Fatal(err)
	}
	var command string
	for _, line := range strings.Split(string(contributing), "\n") {
		if strings.HasPrefix(line, "awk -v h=") {
			command = strings.Replace(line, "## Tickets", "## Section 7", 1)
			command = strings.Replace(command, "docs/setup.md", "GUIDE.md", 1)
			break
		}
	}
	if command == "" {
		t.Fatal("CONTRIBUTING.md no longer contains its section-reading command")
	}
	root := t.TempDir()
	var guide strings.Builder
	guide.WriteString("# Guide\n")
	for section := 1; section <= 80; section++ {
		fmt.Fprintf(&guide, "\n## Section %d\n\n", section)
		fmt.Fprintf(&guide, "Advice number %d. ", section)
		guide.WriteString(strings.Repeat("More detail. ", 40))
		guide.WriteByte('\n')
	}
	writeFile(t, root, "GUIDE.md", guide.String(), 0o644)
	script := filepath.Join(root, "section.sh")
	if err := os.WriteFile(script, []byte(command+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := proc.Command("sh", script)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("section command failed: %v\n%s", err, out)
	}
	if got := strings.Count(string(out), "## "); got != 1 || !strings.Contains(string(out), "Advice number 7.") || strings.Contains(string(out), "Advice number 6.") || strings.Contains(string(out), "Advice number 8.") || strings.Contains(string(out), "Advice number 70.") {
		t.Fatalf("section command output crossed its heading: %s", out)
	}
	missing := strings.Replace(command, "## Section 7", "## Section 777", 1)
	if err := os.WriteFile(script, []byte(missing+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd = proc.Command("sh", script)
	cmd.Dir = root
	if _, err := cmd.CombinedOutput(); err == nil {
		t.Fatal("section command accepted a heading that does not exist")
	}
}

func runContextTicket(t *testing.T, mutate contextMutation, addNoise bool) ([]string, contextMaterials) {
	t.Helper()
	f := newFixture(t, "main")
	prepareContextProject(t, f, mutate, addNoise)
	installContextClients(t, f)
	issue := seedContextIssue(t, f)
	_, err := shellEntryPoint(f.project).run(context.Background(), f.baseEnv(nil), "upkeep", "ticket", "1")
	if err != nil {
		t.Fatalf("upkeep ticket exited %d", shellStatus(err))
	}
	inputs := readContextPrompts(t, f.hub)
	materials := contextMaterials{
		ticketInstructions: readContextMaterial(t, f.project, ".agents/ticket.md"),
		reviewInstructions: readContextMaterial(t, f.project, ".agents/review.md"),
		ticket:             strings.TrimSpace(strings.TrimPrefix(issue, "Fee is wrong\n")),
		comment:            "Use whole cents",
		finding1:           "Important: the first thing is wrong",
		finding2:           "Important: the second thing is wrong",
	}
	return inputs, materials
}

func prepareContextProject(t *testing.T, f *fixture, mutate contextMutation, addNoise bool) {
	t.Helper()
	if err := copyTree(filepath.Join(repoRoot(), "scripts"), filepath.Join(f.project, "scripts")); err != nil {
		t.Fatal(err)
	}
	if err := copyTree(filepath.Join(repoRoot(), ".agents"), filepath.Join(f.project, ".agents")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(f.project, "scripts", "try.sh")); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	writeFile(t, f.project, "scripts/check.sh", "true\n", 0o755)
	if addNoise {
		writeFile(t, f.project, "notes/old.md", strings.Repeat("What we once talked about.\n", 5000), 0o644)
		writeFile(t, f.project, "GUIDE.md", strings.Repeat("Advice for a different task.\n", 1000), 0o644)
		writeFile(t, f.project, "docs/guide.md", strings.Repeat("Other documentation.\n", 500), 0o644)
	}
	if mutate != nil {
		mutate(t, f)
	}
}

func installContextClients(t *testing.T, f *fixture) {
	t.Helper()
	mockGH, err := os.ReadFile(filepath.Join(repoRoot(), "tests", "mock-gh"))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, f.binDir, "gh", string(mockGH), 0o755)
	agent := `#!/bin/sh
n=1
while [ -e "$HUB/input.$n" ]; do n=$((n + 1)); done
printf '%s' "$1" >"$HUB/input.$n"
case $n in
1) echo x >fee ;;
2) echo "Important: the first thing is wrong" ;;
4) echo "Important: the second thing is wrong" ;;
6) echo "Nothing found" ;;
*) echo "$n" >>fee ;;
esac
`
	writeFile(t, f.binDir, "agent", agent, 0o755)
}

func seedContextIssue(t *testing.T, f *fixture) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(f.hub, "issues"), 0o755); err != nil {
		t.Fatal(err)
	}
	issue := "Fee is wrong\nMake it five.\n\n### Done when\n- The fee is five\n\n### Do not touch\n- `rates.txt`\n"
	writeFile(t, f.hub, "issues/1", issue, 0o644)
	writeFile(t, f.hub, "issues/1.comments", `{"comments":[{"author":{"login":"me"},"body":"Use whole cents"}]}`+"\n", 0o644)
	f.commitAndPush(t, "base")
	gitRun(t, f.project, "remote", "set-head", "origin", "-a")
	return issue
}

func readContextPrompts(t *testing.T, hub string) []string {
	t.Helper()
	inputs := make([]string, 0, 6)
	for index := 1; ; index++ {
		data, err := os.ReadFile(filepath.Join(hub, fmt.Sprintf("input.%d", index)))
		if os.IsNotExist(err) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		inputs = append(inputs, string(data))
	}
	if len(inputs) != 6 {
		t.Fatalf("upkeep sent %d agent requests, want 6", len(inputs))
	}
	return inputs
}

func contextBudgetProblems(inputs []string, materials contextMaterials) []string {
	problems := make([]string, 0)
	if len(inputs) != 6 {
		return []string{fmt.Sprintf("got %d prompts, want 6", len(inputs))}
	}
	for index, prompt := range inputs {
		needed := contextPayloads(index, materials)
		remaining := prompt
		for _, payload := range needed {
			count := strings.Count(prompt, payload.content)
			if count != 1 {
				problems = append(problems, fmt.Sprintf("prompt %d has %d copies of %s, want 1", index+1, count, payload.name))
			}
			remaining = strings.ReplaceAll(remaining, payload.content, "")
		}
		if index == 0 && strings.Contains(remaining, "README.md") {
			problems = append(problems, "unlisted README.md")
		}
		limit := contextRemainderLimit(index)
		if got := len(remaining); got > limit {
			problems = append(problems, fmt.Sprintf("prompt %d remainder is %d bytes, limit is %d", index+1, got, limit))
		}
		if duplicated := repeatedLongLineBytes(prompt); duplicated > 0 {
			problems = append(problems, fmt.Sprintf("prompt %d has %d bytes in repeated prompt lines", index+1, duplicated))
		}
	}
	return problems
}

func contextPayloads(index int, m contextMaterials) []contextPayload {
	switch index {
	case 0:
		return []contextPayload{{"ticket instructions", m.ticketInstructions}, {"ticket", m.ticket}, {"comment", m.comment}}
	case 1:
		return []contextPayload{{"review instructions", m.reviewInstructions}, {"ticket", m.ticket}, {"comment", m.comment}}
	case 2:
		return []contextPayload{{"first finding", m.finding1}}
	case 3:
		return []contextPayload{{"review instructions", m.reviewInstructions}, {"ticket", m.ticket}, {"comment", m.comment}, {"first finding", m.finding1}}
	case 4:
		return []contextPayload{{"second finding", m.finding2}}
	default:
		return []contextPayload{{"review instructions", m.reviewInstructions}, {"ticket", m.ticket}, {"comment", m.comment}, {"second finding", m.finding2}}
	}
}

func contextRemainderLimit(index int) int {
	if index == 0 {
		return 150
	}
	if index == 1 || index == 3 || index == 5 {
		return 300
	}
	return 250
}

func repeatedLongLineBytes(prompt string) int {
	seen := make(map[string]bool)
	bytes := 0
	for _, line := range strings.Split(prompt, "\n") {
		if len(line) >= 20 && seen[line] {
			bytes += len(line)
		}
		seen[line] = true
	}
	return bytes
}

func promptSizes(inputs []string) []int {
	sizes := make([]int, len(inputs))
	for index, prompt := range inputs {
		sizes[index] = len(prompt)
	}
	return sizes
}

func readContextMaterial(t *testing.T, root, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(data))
}

func prependToUpkeepPrompt(t *testing.T, f *fixture, value string) {
	t.Helper()
	path := filepath.Join(f.project, "scripts", "upkeep.sh")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	needle := "prompt=\"$prompt\n\n# $title"
	if !strings.Contains(string(data), needle) {
		t.Fatalf("upkeep prompt anchor %q not found", needle)
	}
	updated := strings.Replace(string(data), needle, "prompt=\"$prompt "+value+"\n\n# $title", 1)
	if err := os.WriteFile(path, []byte(updated), 0o755); err != nil {
		t.Fatal(err)
	}
}

func insertIntoSecondLook(t *testing.T, f *fixture, value string) {
	t.Helper()
	path := filepath.Join(f.project, "scripts", "upkeep.sh")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	needle := "look=\"$review"
	if !strings.Contains(string(data), needle) {
		t.Fatalf("second-look anchor %q not found", needle)
	}
	updated := strings.Replace(string(data), needle, needle+" "+value, 1)
	if err := os.WriteFile(path, []byte(updated), 0o755); err != nil {
		t.Fatal(err)
	}
}

func checkInstructionFile(root, name string) error {
	path := filepath.Join(root, filepath.FromSlash(name))
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(data) > 3000 {
		return fmt.Errorf("%s is %d bytes, maximum is 3000", name, len(data))
	}
	if imports := referencedInstructionFiles(root, name, string(data)); len(imports) > 0 {
		return fmt.Errorf("%s references local files: %s", name, strings.Join(imports, ", "))
	}
	return nil
}

func referencedInstructionFiles(root, name, content string) []string {
	cleaned := stripInstructionExamples(content)
	var refs []string
	for _, field := range strings.FieldsFunc(cleaned, isInstructionSeparator) {
		ref, ok := instructionReference(field)
		if ok && localInstructionReferenceExists(root, name, ref) {
			refs = append(refs, "@"+ref)
		}
	}
	sort.Strings(refs)
	return refs
}

func stripInstructionExamples(content string) string {
	var cleaned strings.Builder
	inCode := false
	for _, line := range strings.Split(content, "\n") {
		if isInstructionFence(line) {
			inCode = !inCode
			continue
		}
		if inCode {
			continue
		}
		cleaned.WriteString(stripInlineInstructionCode(line))
		cleaned.WriteByte('\n')
	}
	return cleaned.String()
}

func isInstructionFence(line string) bool {
	trimmed := strings.TrimSpace(line)
	return strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~")
}

func stripInlineInstructionCode(line string) string {
	for {
		start := strings.IndexByte(line, '`')
		if start < 0 {
			return line
		}
		end := strings.IndexByte(line[start+1:], '`')
		if end < 0 {
			return line[:start]
		}
		line = line[:start] + line[start+end+2:]
	}
}

func isInstructionSeparator(r rune) bool {
	return r == ' ' || r == '\t' || r == '\n' || r == '(' || r == ')'
}

func instructionReference(field string) (string, bool) {
	if !strings.HasPrefix(field, "@") {
		return "", false
	}
	ref := strings.TrimLeft(field[1:], "@")
	ref = strings.TrimRight(ref, ".,;:!?")
	return ref, ref != ""
}

func localInstructionReferenceExists(root, name, ref string) bool {
	if name == "CLAUDE.md" && ref == "AGENTS.md" {
		return false
	}
	_, err := os.Stat(filepath.Join(root, filepath.FromSlash(ref)))
	return err == nil
}
