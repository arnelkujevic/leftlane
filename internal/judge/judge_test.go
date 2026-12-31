package judge

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

const (
	baseSHA      = "1111111111111111111111111111111111111111"
	candidateSHA = "2222222222222222222222222222222222222222"
)

type fakeClient struct {
	ancestor  bool
	touched   []string
	pathErr   error
	checkErr  error
	checkCode int
	checks    []string
	paths     int
}

func (f *fakeClient) IsAncestor(base, candidate string) bool { return f.ancestor }

func (f *fakeClient) CheckProtectedPaths(base, candidate string) ([]string, error) {
	f.paths++
	return append([]string(nil), f.touched...), f.pathErr
}

func (f *fakeClient) RunCheck(_ context.Context, command string) (int, error) {
	f.checks = append(f.checks, command)
	return f.checkCode, f.checkErr
}

func TestCheckCreatesVerifiedAfterPathsAndCommandsPass(t *testing.T) {
	client := &fakeClient{ancestor: true, touched: []string{"docs/note.md"}}
	got, err := Check(context.Background(), Options{Base: baseSHA, Candidate: candidateSHA, Checks: []string{"scripts/check.sh"}}, client)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Valid() || got.Base() != baseSHA || got.Candidate() != candidateSHA {
		t.Fatalf("incomplete verified result: %+v", got)
	}
	if !reflect.DeepEqual(got.Checks(), []CheckResult{{Name: "scripts/check.sh"}}) || !reflect.DeepEqual(got.PathWarnings(), client.touched) {
		t.Fatalf("unexpected evidence: checks=%+v warnings=%v", got.Checks(), got.PathWarnings())
	}
	if client.paths != 1 || !reflect.DeepEqual(client.checks, []string{"scripts/check.sh"}) {
		t.Fatalf("checks were not run exactly once: path=%d checks=%v", client.paths, client.checks)
	}
}

func TestCheckRejectsStrictPathChangeAndFailedCheck(t *testing.T) {
	for _, client := range []*fakeClient{
		{ancestor: true, touched: []string{"scripts/check.sh"}},
		{ancestor: true, checkCode: 1},
		{ancestor: true, checkErr: errors.New("runner unavailable")},
	} {
		strict := len(client.touched) > 0
		if got, err := Check(context.Background(), Options{Base: baseSHA, Candidate: candidateSHA, Checks: []string{"check"}, StrictPath: strict}, client); err == nil || got.Valid() {
			t.Fatalf("unsafe candidate verified: %+v %v", got, err)
		}
	}
}
