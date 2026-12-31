package upkeep

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arnelkujevic/leftlane/internal/ticket"
)

type fakeSplitServer struct {
	children   []ChildRef
	titles     map[string]ChildRef
	subLinks   map[int64]bool
	edges      map[string]bool
	createErr  int // fail on N-th create AFTER storing on server (lost reply!)
	linkErr    int // fail on N-th link
	edgeErr    int // fail on N-th edge
	creates    int
	links      int
	edgesAdded int
	nextNum    int
	nextID     int64
}

func newFakeSplitServer() *fakeSplitServer {
	return &fakeSplitServer{
		titles:   make(map[string]ChildRef),
		subLinks: make(map[int64]bool),
		edges:    make(map[string]bool),
		nextNum:  10,
		nextID:   1000,
	}
}

func edgeKey(child int, blocker int64) string {
	return string(rune(child)) + ":" + string(rune(blocker))
}

func (f *fakeSplitServer) CreateChildIssue(title, body string) (ChildRef, error) {
	f.creates++
	ref := ChildRef{Number: f.nextNum, ID: f.nextID}
	f.nextNum++
	f.nextID++
	f.children = append(f.children, ref)
	f.titles[title] = ref
	if f.createErr > 0 && f.creates == f.createErr {
		return ChildRef{}, errors.New("lost reply after create")
	}
	return ref, nil
}

func (f *fakeSplitServer) FindChildByTitle(parentIssue int, title string) (ChildRef, bool, error) {
	ref, ok := f.titles[title]
	return ref, ok, nil
}

func (f *fakeSplitServer) HasSubIssueLink(parentIssue int, childID int64) (bool, error) {
	return f.subLinks[childID], nil
}

func (f *fakeSplitServer) LinkSubIssue(parentIssue int, childID int64) error {
	f.links++
	if f.linkErr > 0 && f.links == f.linkErr {
		return errors.New("interrupted link")
	}
	f.subLinks[childID] = true
	return nil
}

func (f *fakeSplitServer) HasBlockedByEdge(childNumber int, blockerID int64) (bool, error) {
	return f.edges[edgeKey(childNumber, blockerID)], nil
}

func (f *fakeSplitServer) AddBlockedByEdge(childNumber int, blockerID int64) error {
	f.edgesAdded++
	if f.edgeErr > 0 && f.edgesAdded == f.edgeErr {
		return errors.New("interrupted edge")
	}
	f.edges[edgeKey(childNumber, blockerID)] = true
	return nil
}

func TestResumableEpicSplittingEveryWriteInterrupted(t *testing.T) {
	answer := strings.Join([]string{
		"Task: Step one",
		"### Done when",
		"- one works",
		"Task: Step two",
		"### Done when",
		"- two works",
		"Task: Step three",
		"### Done when",
		"- three works",
	}, "\n")
	tasks, err := ParseTasks(answer)
	if err != nil || len(tasks) != 3 {
		t.Fatalf("ParseTasks got %d tasks, err=%v", len(tasks), err)
	}

	// Missing Done when fails closed before creating any child.
	if _, err := ParseTasks("Task: Bad\n### Notes\nno done when\n"); err == nil || !strings.Contains(err.Error(), "Done when") {
		t.Fatalf("expected missing Done when error, got %v", err)
	}

	// Interrupt at create (#2 lost reply), link (#2), and dependency edge (#2),
	// verifying restart yields EXACTLY 1 copy of each child and edge.
	for _, tc := range []struct {
		name      string
		createErr int
		linkErr   int
		edgeErr   int
	}{
		{"interrupt_create_lost_reply", 2, 0, 0},
		{"interrupt_link", 0, 2, 0},
		{"interrupt_edge", 0, 0, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			splitDir := filepath.Join(t.TempDir(), "upkeep-split-1")
			if err := SaveSplitState(splitDir, tasks); err != nil {
				t.Fatal(err)
			}
			srv := newFakeSplitServer()
			srv.createErr = tc.createErr
			srv.linkErr = tc.linkErr
			srv.edgeErr = tc.edgeErr

			if _, err := SplitEpic(1, splitDir, srv); err == nil {
				t.Fatal("expected first run to interrupt")
			}
			// Clear injected fault and resume.
			srv.createErr, srv.linkErr, srv.edgeErr = 0, 0, 0
			res, err := SplitEpic(1, splitDir, srv)
			if err != nil {
				t.Fatalf("resume failed: %v (unfinished=%v)", err, res.Unfinished)
			}
			if len(srv.children) != 3 {
				t.Fatalf("expected 3 unique children, got %d", len(srv.children))
			}
			if len(srv.subLinks) != 3 {
				t.Fatalf("expected 3 unique sub-issue links, got %d", len(srv.subLinks))
			}
			if len(srv.edges) != 2 {
				t.Fatalf("expected 2 unique blocked-by edges, got %d", len(srv.edges))
			}
			if _, err := os.Stat(splitDir); !os.IsNotExist(err) {
				t.Fatal("splitDir should be removed after completion")
			}
			t.Logf("%s: children=%d links=%d edges=%d api_creates=%d", tc.name, len(srv.children), len(srv.subLinks), len(srv.edges), srv.creates)
		})
	}
}

type fakeDispatchClient struct {
	prs          []OpenPRItem
	prComments   map[int]string
	repairCounts map[string]int
	issues       []int
	prStarted    []PrioritizedPR
	ticketRuns   []int
	epicResumes  []int
	cleanupRuns  []bool
	remoteWrites int
	apiCalls     int
}

func (f *fakeDispatchClient) ListOpenIssues(owner string, limit int) ([]int, error) {
	f.apiCalls++
	return f.issues, nil
}
func (f *fakeDispatchClient) GetIssueStatus(issue int) (string, string, error) {
	f.apiCalls++
	return "OPEN", "me", nil
}
func (f *fakeDispatchClient) HasOpenPR(headBranch string) (bool, error) {
	f.apiCalls++
	return false, nil
}
func (f *fakeDispatchClient) ListOwnerCommentsJSONL(issue int, owner string) ([]byte, error) {
	f.apiCalls++
	return nil, nil
}
func (f *fakeDispatchClient) GetDependencies(issue int) (int, int, error) {
	f.apiCalls++
	return 0, 0, nil
}
func (f *fakeDispatchClient) ListOpenPRs(owner string) ([]OpenPRItem, error) {
	f.apiCalls++
	return f.prs, nil
}
func (f *fakeDispatchClient) LastOwnerPRComment(pr int, owner string) (string, error) {
	f.apiCalls++
	return f.prComments[pr], nil
}
func (f *fakeDispatchClient) RepairAttempts(headBranch string) (int, error) {
	return f.repairCounts[headBranch], nil
}
func (f *fakeDispatchClient) StartPRJob(pr PrioritizedPR) error {
	f.prStarted = append(f.prStarted, pr)
	return nil
}
func (f *fakeDispatchClient) StartTicketWriter(issue int) error {
	f.ticketRuns = append(f.ticketRuns, issue)
	return nil
}
func (f *fakeDispatchClient) ResumeEpicSplit(issue int) error {
	f.epicResumes = append(f.epicResumes, issue)
	return nil
}
func (f *fakeDispatchClient) RunCleanup(dry bool) error {
	f.cleanupRuns = append(f.cleanupRuns, dry)
	if !dry {
		f.remoteWrites++
	}
	return nil
}
func (f *fakeDispatchClient) RunPreflight() (int, string) { return 0, "pass" }

var _ ticket.Client = (*fakeDispatchClient)(nil)

func TestDispatchPriorityDryRunAndPreflight(t *testing.T) {
	reviewPR := OpenPRItem{Number: 12, HeadRefName: "ticket/12"}
	reviewPR.Reviews = []struct {
		Author struct {
			Login string `json:"login"`
		} `json:"author"`
	}{{Author: struct {
		Login string `json:"login"`
	}{Login: "me"}}}

	// 1. Draft already in review never starts a fresh ticket writer.
	dc := &fakeDispatchClient{
		prs:    []OpenPRItem{reviewPR},
		issues: []int{99},
	}
	res, err := Dispatch(DispatchOptions{Job: "ticket", Owner: "me", Client: dc})
	if err != nil || res.Action != "pr_review" || res.Target != 12 {
		t.Fatalf("expected pr_review #12, got %+v err=%v", res, err)
	}
	if len(dc.ticketRuns) != 0 {
		t.Fatalf("draft in review must never start ticket writer, ran=%v", dc.ticketRuns)
	}
	if got := PrioritizePRs([]OpenPRItem{reviewPR}, "me"); len(got) != 1 || got[0].Issue != 12 {
		t.Fatalf("PR repair context = %+v, want issue 12", got)
	}
	t.Logf("fixed queue (review PR ahead of ticket #99): action=%s api_calls=%d model_runs=%d", res.Action, dc.apiCalls, res.ModelRuns)

	// 2. Red PR prioritized over review PR; skipped when Question: comment is pending.
	redPR := OpenPRItem{Number: 15, HeadRefName: "ticket/15"}
	redPR.StatusCheckRollup = []struct {
		Conclusion string `json:"conclusion"`
		State      string `json:"state"`
		Status     string `json:"status"`
	}{{Conclusion: "FAILURE"}}
	dc2 := &fakeDispatchClient{
		prs:        []OpenPRItem{reviewPR, redPR},
		prComments: map[int]string{15: "Question: need input"},
		issues:     []int{99},
	}
	res2, err := Dispatch(DispatchOptions{Job: "ticket", Owner: "me", Client: dc2})
	if err != nil || res2.Action != "pr_review" || res2.Target != 12 {
		t.Fatalf("expected red PR with Question to defer to review PR #12, got %+v err=%v", res2, err)
	}

	// 3. Dry run produces zero remote writes and rejects explicit ticket number.
	dc3 := &fakeDispatchClient{prs: []OpenPRItem{reviewPR}, issues: []int{99}}
	dryRes, err := Dispatch(DispatchOptions{Job: "cleanup", Owner: "me", Dry: true, Client: dc3})
	if err != nil || dryRes.Action != "cleanup" || dryRes.ExitCode != 0 || dc3.remoteWrites != 0 || dc3.apiCalls != 0 {
		t.Fatalf("dry run violated zero-write invariant: res=%+v err=%v writes=%d api=%d", dryRes, err, dc3.remoteWrites, dc3.apiCalls)
	}
	if _, err := Dispatch(DispatchOptions{Job: "ticket", Owner: "me", Requested: 1, Dry: true, Client: dc3}); err == nil {
		t.Fatal("expected DRY + ticket number to fail")
	}

	// 4. Preflight mode returns pass/0 without calling queue APIs.
	dc4 := &fakeDispatchClient{}
	pfRes, err := Dispatch(DispatchOptions{Job: "review-preflight", Client: dc4})
	if err != nil || pfRes.Action != "preflight" || pfRes.ExitCode != 0 || pfRes.Reason != "pass" || dc4.apiCalls != 0 {
		t.Fatalf("preflight unexpected: %+v err=%v api=%d", pfRes, err, dc4.apiCalls)
	}
}
