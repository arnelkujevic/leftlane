package land

import (
	"errors"
	"strings"
	"testing"
)

func boolPtr(v bool) *bool { return &v }

const (
	baseSHA1 = "1111111111111111111111111111111111111111"
	baseSHA2 = "2222222222222222222222222222222222222222"
	headSHA1 = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	headSHA2 = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

type fakeClient struct {
	initial     PRState
	after       PRState
	initialTip  string
	afterTip    string
	afterHead   string
	fetchErr    error
	afterErr    error
	fetches     int
	tipReads    int
	mergeCalls  int
	mergedSHAs  []string
	mergedMeths []string
}

func (f *fakeClient) FetchPR(number int) (PRState, error) {
	f.fetches++
	if f.fetches == 1 {
		if f.fetchErr != nil {
			return PRState{}, f.fetchErr
		}
		return f.initial, nil
	}
	if f.afterErr != nil {
		return PRState{}, f.afterErr
	}
	return f.after, nil
}

func (f *fakeClient) BaseTip(baseBranch string) (string, error) {
	f.tipReads++
	if f.tipReads == 1 {
		return f.initialTip, nil
	}
	return f.afterTip, nil
}

func (f *fakeClient) Integrate(pr PRState, baseTip string) (string, error) {
	if f.afterHead != "" {
		return f.afterHead, nil
	}
	return pr.HeadRefOid, nil
}

func (f *fakeClient) Merge(number int, method, matchHeadSHA string) error {
	f.mergeCalls++
	f.mergedSHAs = append(f.mergedSHAs, matchHeadSHA)
	f.mergedMeths = append(f.mergedMeths, method)
	return nil
}

func approvedGreenPR(head string) PRState {
	return PRState{
		Number:            42,
		State:             "OPEN",
		IsDraft:           boolPtr(false),
		IsCrossRepository: boolPtr(false),
		ReviewDecision:    "APPROVED",
		BaseRefName:       "main",
		HeadRefName:       "feat/ok",
		HeadRefOid:        head,
		StatusCheckRollup: []CheckEntry{
			{Name: "check", Status: "COMPLETED", Conclusion: "SUCCESS"},
		},
	}
}

func TestLandRefusalsAndApprovedSHABoundMerge(t *testing.T) {
	// Fully approved fixture -> exactly 1 SHA-bound merge call.
	okPR := approvedGreenPR(headSHA1)
	fc := &fakeClient{initial: okPR, after: okPR, initialTip: baseSHA1, afterTip: baseSHA1}
	res, err := Land(LandOptions{PR: 42, BaseBranch: "main", Method: "merge", RequireApproval: true, Client: fc})
	if err != nil || !res.Merged || res.MergeCalls != 1 || fc.mergedSHAs[0] != headSHA1 {
		t.Fatalf("approved fixture failed: res=%+v err=%v shas=%v", res, err, fc.mergedSHAs)
	}
	t.Logf("approved merge: api_calls=%d merge_calls=%d elapsed=%s head=%s", res.APICalls, res.MergeCalls, res.Elapsed, res.HeadSHA)

	// Draft -> 0 merge calls.
	draft := approvedGreenPR(headSHA1)
	draft.IsDraft = boolPtr(true)

	// Fork -> 0 merge calls.
	fork := approvedGreenPR(headSHA1)
	fork.IsCrossRepository = boolPtr(true)

	// Moved base -> 0 merge calls.
	// New head -> 0 merge calls.
	newHead := approvedGreenPR(headSHA2)

	// Approval lost/dismissed after integration -> 0 merge calls.
	lostApproval := approvedGreenPR(headSHA1)
	lostApproval.ReviewDecision = "REVIEW_REQUIRED"

	// Missing approval -> 0 merge calls.
	missingApproval := approvedGreenPR(headSHA1)
	missingApproval.ReviewDecision = ""

	// Unrelated green check (missing required "check") -> 0 merge calls.
	unrelatedCheck := approvedGreenPR(headSHA1)
	unrelatedCheck.StatusCheckRollup = []CheckEntry{{Name: "lint", Status: "COMPLETED", Conclusion: "SUCCESS"}}

	// Red required check -> 0 merge calls.
	redCheck := approvedGreenPR(headSHA1)
	redCheck.StatusCheckRollup = []CheckEntry{{Name: "check", Status: "COMPLETED", Conclusion: "FAILURE"}}

	cases := []struct {
		name    string
		client  *fakeClient
		wantErr string
	}{
		{"draft", &fakeClient{initial: draft, after: draft, initialTip: baseSHA1, afterTip: baseSHA1}, "draft"},
		{"fork", &fakeClient{initial: fork, after: fork, initialTip: baseSHA1, afterTip: baseSHA1}, "fork"},
		{"moved_base", &fakeClient{initial: okPR, after: okPR, initialTip: baseSHA1, afterTip: baseSHA2}, "moved"},
		{"new_head", &fakeClient{initial: okPR, after: newHead, initialTip: baseSHA1, afterTip: baseSHA1}, "head changed"},
		{"approval_lost_after_integration", &fakeClient{initial: okPR, after: lostApproval, initialTip: baseSHA1, afterTip: baseSHA1}, "approval required"},
		{"missing_approval", &fakeClient{initial: okPR, after: missingApproval, initialTip: baseSHA1, afterTip: baseSHA1}, "approval required"},
		{"unrelated_green_check", &fakeClient{initial: okPR, after: unrelatedCheck, initialTip: baseSHA1, afterTip: baseSHA1}, "missing"},
		{"red_check", &fakeClient{initial: okPR, after: redCheck, initialTip: baseSHA1, afterTip: baseSHA1}, "red"},
		{"unknown_initial_api", &fakeClient{fetchErr: errors.New("502 Bad Gateway")}, "cannot read"},
		{"unknown_reread_api", &fakeClient{initial: okPR, afterErr: errors.New("502 Bad Gateway"), initialTip: baseSHA1, afterTip: baseSHA1}, "cannot re-read"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := Land(LandOptions{PR: 42, BaseBranch: "main", Method: "merge", RequireApproval: true, Client: tc.client})
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("%s: expected error containing %q, got res=%+v err=%v", tc.name, tc.wantErr, res, err)
			}
			if res.Merged || res.MergeCalls != 0 || tc.client.mergeCalls != 0 {
				t.Fatalf("%s: refused PR must make 0 merge calls, got %d", tc.name, tc.client.mergeCalls)
			}
		})
	}
}

func TestParsePRStateRejectsIncomplete(t *testing.T) {
	for name, raw := range map[string]string{
		"empty":      "",
		"bad_json":   "{",
		"missing_id": `{"state":"OPEN","isDraft":false}`,
	} {
		if _, err := ParsePRState([]byte(raw)); err == nil {
			t.Fatalf("%s: expected error for %q", name, raw)
		}
	}
}
