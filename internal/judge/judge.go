// Package judge turns a candidate into unforgeable check evidence.
package judge

import (
	"context"
	"fmt"
	"regexp"
)

var shaPattern = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// CheckResult records one required command that completed successfully.
type CheckResult struct {
	Name     string
	ExitCode int
}

// Verified is evidence that a candidate descends from Base and every required
// check passed. Its fields can only be populated by Check.
type Verified struct {
	base         string
	candidate    string
	checks       []CheckResult
	pathWarnings []string
	scopeChecked bool
}

// Valid reports whether this value contains complete, passing evidence.
func (v Verified) Valid() bool {
	if !shaPattern.MatchString(v.base) || !shaPattern.MatchString(v.candidate) || !v.scopeChecked || len(v.checks) == 0 {
		return false
	}
	for _, check := range v.checks {
		if check.Name == "" || check.ExitCode != 0 {
			return false
		}
	}
	return true
}

// Base returns the commit the candidate was checked against.
func (v Verified) Base() string { return v.base }

// Candidate returns the exact commit that passed every check.
func (v Verified) Candidate() string { return v.candidate }

// Checks returns a copy of the passing check results.
func (v Verified) Checks() []CheckResult { return append([]CheckResult(nil), v.checks...) }

// PathWarnings returns protected paths found when strict-path refusal is off.
func (v Verified) PathWarnings() []string { return append([]string(nil), v.pathWarnings...) }

// Client provides the external observations used by Check.
type Client interface {
	IsAncestor(base, candidate string) bool
	CheckProtectedPaths(base, candidate string) ([]string, error)
	RunCheck(context.Context, string) (int, error)
}

// Options are the facts a ticket run requires before it may be published.
type Options struct {
	Base       string
	Candidate  string
	Checks     []string
	StrictPath bool
}

// Check is the sole constructor for valid Verified values.
func Check(ctx context.Context, opts Options, client Client) (Verified, error) {
	if client == nil {
		return Verified{}, fmt.Errorf("judge client is required")
	}
	if !shaPattern.MatchString(opts.Base) || !shaPattern.MatchString(opts.Candidate) {
		return Verified{}, fmt.Errorf("invalid base or candidate commit")
	}
	if !client.IsAncestor(opts.Base, opts.Candidate) {
		return Verified{}, fmt.Errorf("candidate does not descend from base")
	}
	if len(opts.Checks) == 0 {
		return Verified{}, fmt.Errorf("at least one project check is required")
	}
	touched, err := client.CheckProtectedPaths(opts.Base, opts.Candidate)
	if err != nil {
		return Verified{}, fmt.Errorf("check protected paths: %w", err)
	}
	if opts.StrictPath && len(touched) > 0 {
		return Verified{}, fmt.Errorf("refused changes to protected paths: %v", touched)
	}
	results := make([]CheckResult, 0, len(opts.Checks))
	for _, command := range opts.Checks {
		if command == "" {
			return Verified{}, fmt.Errorf("empty project check")
		}
		code, err := client.RunCheck(ctx, command)
		if err != nil {
			return Verified{}, fmt.Errorf("run project check %q: %w", command, err)
		}
		if code != 0 {
			return Verified{}, fmt.Errorf("project check %q exited %d", command, code)
		}
		results = append(results, CheckResult{Name: command, ExitCode: code})
	}
	return Verified{
		base:         opts.Base,
		candidate:    opts.Candidate,
		checks:       results,
		pathWarnings: append([]string(nil), touched...),
		scopeChecked: true,
	}, nil
}
