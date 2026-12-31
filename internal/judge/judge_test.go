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
	t.Run("protected path", func(t *testing.T) {
		client := &fakeClient{ancestor: true, touched: []string{"scripts/check.sh"}}
		if got, err := Check(context.Background(), Options{Base: baseSHA, Candidate: candidateSHA, Checks: []string{"check"}, StrictPath: true}, client); err == nil || got.Valid() {
			t.Fatalf("protected change verified: %+v %v", got, err)
		}
		if client.paths != 1 || len(client.checks) != 0 {
			t.Fatalf("project check ran after scope refusal: path=%d checks=%v", client.paths, client.checks)
		}
	})
	t.Run("failed command", func(t *testing.T) {
		client := &fakeClient{ancestor: true, checkCode: 1}
		if got, err := Check(context.Background(), Options{Base: baseSHA, Candidate: candidateSHA, Checks: []string{"check"}}, client); err == nil || got.Valid() {
			t.Fatalf("failed check verified: %+v %v", got, err)
		}
	})
	t.Run("unknown check result", func(t *testing.T) {
		client := &fakeClient{ancestor: true, checkErr: errors.New("runner unavailable")}
		if got, err := Check(context.Background(), Options{Base: baseSHA, Candidate: candidateSHA, Checks: []string{"check"}}, client); err == nil || got.Valid() {
			t.Fatalf("unknown check verified: %+v %v", got, err)
		}
	})
}

func TestZeroValueIsNotVerified(t *testing.T) {
	if (Verified{}).Valid() {
		t.Fatal("zero-value Verified is valid")
	}
}
