package ticket

import (
	"regexp"
	"strings"
)

var (
	doNotTouchStartRe = regexp.MustCompile(`^### Do not touch\s*$`)
	sectionBreakRe    = regexp.MustCompile(`^### `)
	bulletPathRe      = regexp.MustCompile("^\\s*[-*]\\s+([^\\s`]*\\.[^\\s`]*)")
	backtickSpanRe    = regexp.MustCompile("`([^`]+)`")
	slashPathRe       = regexp.MustCompile(`(?:^|[\s(,])([^\s(,;)]*/[^\s(,;)]*)`)
)

// ParseDoNotTouch extracts normalized protected path patterns from the
// "### Do not touch" section of an issue body.
func ParseDoNotTouch(body []byte) []string {
	in := false
	var raw []string
	for _, line := range strings.Split(string(body), "\n") {
		if doNotTouchStartRe.MatchString(line) {
			in = true
			continue
		}
		if in && sectionBreakRe.MatchString(line) {
			break
		}
		if !in {
			continue
		}
		if m := bulletPathRe.FindStringSubmatch(line); m != nil {
			raw = append(raw, m[1])
		}
		for _, m := range backtickSpanRe.FindAllStringSubmatch(line, -1) {
			raw = append(raw, m[1])
		}
		stripped := backtickSpanRe.ReplaceAllString(line, " ")
		for _, m := range slashPathRe.FindAllStringSubmatch(stripped, -1) {
			raw = append(raw, m[1])
		}
	}
	var out []string
	for _, p := range raw {
		p = strings.TrimRight(p, ".,;:)")
		p = strings.TrimPrefix(p, "./")
		p = strings.TrimRight(p, "/")
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func compilePathPattern(pat string) (*regexp.Regexp, error) {
	var b strings.Builder
	b.WriteByte('^')
	for i := 0; i < len(pat); i++ {
		switch pat[i] {
		case '*':
			b.WriteString("[^/]*")
		case '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(pat[i : i+1]))
		}
	}
	b.WriteString("(?:/|$)")
	return regexp.Compile(b.String())
}

// MatchProtectedPaths returns changed paths (deduplicated, first-seen order)
// that match any pattern in the issue's "### Do not touch" section. Pass
// output from `git diff --no-renames --name-only -z` so both sides of renames
// are checked strictly.
func MatchProtectedPaths(body []byte, changedPaths []string) ([]string, error) {
	patterns := ParseDoNotTouch(body)
	if len(patterns) == 0 || len(changedPaths) == 0 {
		return nil, nil
	}
	compiled := make([]*regexp.Regexp, 0, len(patterns))
	for _, p := range patterns {
		re, err := compilePathPattern(p)
		if err != nil {
			return nil, err
		}
		compiled = append(compiled, re)
	}
	seen := make(map[string]bool)
	var hits []string
	for _, f := range changedPaths {
		if f == "" || seen[f] {
			continue
		}
		for _, re := range compiled {
			if re.MatchString(f) {
				seen[f] = true
				hits = append(hits, f)
				break
			}
		}
	}
	return hits, nil
}
