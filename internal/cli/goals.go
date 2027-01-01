package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type goalSpec struct {
	Subsystem string
	Invariant string
	Proof     string
	Files     []string
}

var coreGoals = []goalSpec{
	{
		Subsystem: "snapshot",
		Invariant: "byte parity, atomic manifest write, preserves prior list on error",
		Proof:     "sh tests/upgrade.test.sh && sh tests/verify.test.sh",
		Files:     []string{"snapshot.sh", "tests/upgrade.test.sh", "tests/verify.test.sh"},
	},
	{
		Subsystem: "policy",
		Invariant: "zero drift across kit copies and ordered timeouts",
		Proof:     "go test ./acceptance -run '^(TestWorkflowPolicyContract|TestPolicyEntrypointsAndPlantedFaults)$' -count=1",
		Files:     []string{"scripts/policy.json", "scripts/render-policy.sh", "acceptance/policy_test.go"},
	},
	{
		Subsystem: "gate",
		Invariant: "red/empty/timed-out suites fail; opt-in timings leak no paths or env",
		Proof:     "sh scripts/check.sh",
		Files:     []string{"scripts/check.sh", "verify.sh"},
	},
	{
		Subsystem: "stop-push-limit",
		Invariant: "stop hook JSON contract, 3-strike breaker, process-group kill, secret scan",
		Proof:     "go test ./acceptance -run '^(TestStopAcceptance|TestCheckAcceptance)' -count=1 && go test ./internal/check -run '^(TestMigratedStopAndPolicyAreNotRequiredAsShellSuites|TestSuiteVerdicts)
	},
	{
		Subsystem: "upkeep-context",
		Invariant: "bounded prompts, zero duplicates, base-test replay, explicit unknown states",
		Proof:     "go test ./acceptance -run '^(TestTicketPromptsContainOnlyNeededContext|TestUnrelatedRepositoryNotesDoNotChangeTicketPrompts|TestTicketPromptBudgetDetectsPlantedGrowth|TestProjectAgentInstructionsStayBoundedAndDoNotImportFiles|TestGoalsExposeUnknownLiveMetrics|TestInstructionReferenceParserIgnoresEmailAndCode|TestInstructionFileRejectsReferencesToLocalGuides|TestContributionSectionCommandPrintsOnlyRequestedHeading)$' -count=1 && sh tests/replay.test.sh && sh tests/upkeep.test.sh",
		Files:     []string{"scripts/upkeep.sh", "acceptance/context_test.go", "tests/replay.test.sh", "tests/upkeep.test.sh"},
	},
}

var promptFiles = []string{
	"AGENTS.md",
	".agents/ticket.md",
	".agents/review.md",
	".agents/cleanup.md",
}

// runGoals reports live repository proof availability, prompt sizes, and unmeasured live metrics.
// It performs no network calls or writes and returns 1 if any required proof file is missing.
func runGoals(dir string, stdout, stderr io.Writer) int {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		fmt.Fprintf(stderr, "goals: not a directory: %s\n", dir)
		return 2
	}

	missing := 0
	fmt.Fprintln(stdout, "SUBSYSTEM\tSTATUS\tINVARIANT\tPROOF")
	for _, g := range coreGoals {
		var absent []string
		for _, rel := range g.Files {
			p := filepath.Join(dir, filepath.FromSlash(rel))
			st, err := os.Stat(p)
			if err != nil || st.IsDir() {
				absent = append(absent, rel)
			}
		}
		status := "ok"
		if len(absent) > 0 {
			status = "missing:" + strings.Join(absent, ",")
			missing++
		}
		fmt.Fprintf(stdout, "%s\t%s\t%s\t%s\n", g.Subsystem, status, g.Invariant, g.Proof)
	}

	fmt.Fprintln(stdout, "\nMETRIC\tVALUE")
	for _, rel := range promptFiles {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		st, err := os.Stat(p)
		if err != nil || st.IsDir() {
			fmt.Fprintf(stdout, "%s_bytes\tmissing\n", rel)
			missing++
			continue
		}
		fmt.Fprintf(stdout, "%s_bytes\t%d\n", rel, st.Size())
	}
	fmt.Fprintln(stdout, "live_model_pass_rate\tunknown (requires controlled live trials)")
	fmt.Fprintln(stdout, "live_token_usage\tunknown (requires controlled live trials)")
	fmt.Fprintln(stdout, "real_reviewer_host_sandbox\tunknown (requires operator host probe)")

	if missing > 0 {
		return 1
	}
	return 0
}
 -count=1",
		Files:     []string{"scripts/stop.sh", "scripts/limit", "internal/check/check.go", "internal/check/check_test.go", "acceptance/harness_test.go", "acceptance/stop_test.go", "acceptance/stop_output_test.go", "acceptance/stop_output_edge_test.go", "acceptance/stop_install_test.go", "acceptance/check_test.go"},
	},
	{
		Subsystem: "upkeep-context",
		Invariant: "bounded prompts, zero duplicates, base-test replay, explicit unknown states",
		Proof:     "go test ./acceptance -run '^(TestTicketPromptsContainOnlyNeededContext|TestUnrelatedRepositoryNotesDoNotChangeTicketPrompts|TestTicketPromptBudgetDetectsPlantedGrowth|TestProjectAgentInstructionsStayBoundedAndDoNotImportFiles|TestGoalsExposeUnknownLiveMetrics|TestInstructionReferenceParserIgnoresEmailAndCode|TestInstructionFileRejectsReferencesToLocalGuides|TestContributionSectionCommandPrintsOnlyRequestedHeading)$' -count=1 && sh tests/replay.test.sh && sh tests/upkeep.test.sh",
		Files:     []string{"scripts/upkeep.sh", "acceptance/context_test.go", "tests/replay.test.sh", "tests/upkeep.test.sh"},
	},
}

var promptFiles = []string{
	"AGENTS.md",
	".agents/ticket.md",
	".agents/review.md",
	".agents/cleanup.md",
}

// runGoals reports live repository proof availability, prompt sizes, and unmeasured live metrics.
// It performs no network calls or writes and returns 1 if any required proof file is missing.
func runGoals(dir string, stdout, stderr io.Writer) int {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		fmt.Fprintf(stderr, "goals: not a directory: %s\n", dir)
		return 2
	}

	missing := 0
	fmt.Fprintln(stdout, "SUBSYSTEM\tSTATUS\tINVARIANT\tPROOF")
	for _, g := range coreGoals {
		var absent []string
		for _, rel := range g.Files {
			p := filepath.Join(dir, filepath.FromSlash(rel))
			st, err := os.Stat(p)
			if err != nil || st.IsDir() {
				absent = append(absent, rel)
			}
		}
		status := "ok"
		if len(absent) > 0 {
			status = "missing:" + strings.Join(absent, ",")
			missing++
		}
		fmt.Fprintf(stdout, "%s\t%s\t%s\t%s\n", g.Subsystem, status, g.Invariant, g.Proof)
	}

	fmt.Fprintln(stdout, "\nMETRIC\tVALUE")
	for _, rel := range promptFiles {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		st, err := os.Stat(p)
		if err != nil || st.IsDir() {
			fmt.Fprintf(stdout, "%s_bytes\tmissing\n", rel)
			missing++
			continue
		}
		fmt.Fprintf(stdout, "%s_bytes\t%d\n", rel, st.Size())
	}
	fmt.Fprintln(stdout, "live_model_pass_rate\tunknown (requires controlled live trials)")
	fmt.Fprintln(stdout, "live_token_usage\tunknown (requires controlled live trials)")
	fmt.Fprintln(stdout, "real_reviewer_host_sandbox\tunknown (requires operator host probe)")

	if missing > 0 {
		return 1
	}
	return 0
}
