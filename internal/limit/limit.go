package limit

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// DefaultGracePeriod matches scripts/limit (20 * 100ms = 2s before SIGKILL).
const DefaultGracePeriod = 2 * time.Second

// Options controls execution of a bounded subprocess.
type Options struct {
	Stdin       io.Reader
	Stdout      io.Writer
	Stderr      io.Writer
	Env         []string
	Dir         string
	GracePeriod time.Duration
	Now         func() time.Time
}

// ParseSeconds accepts only positive base-10 integers without leading zeros.
func ParseSeconds(raw string) (int, error) {
	if raw == "" || raw[0] == '0' {
		return 0, fmt.Errorf("invalid timeout %q: expected positive whole seconds", raw)
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] < '0' || raw[i] > '9' {
			return 0, fmt.Errorf("invalid timeout %q: expected positive whole seconds", raw)
		}
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("invalid timeout %q: expected positive whole seconds", raw)
	}
	return n, nil
}

// resolveDeadline honors an inherited LIMIT_DEADLINE epoch by never extending it.
// Returns (effectiveSeconds, deadlineEpoch, expired).
func resolveDeadline(requested int, env []string, nowUnix int64) (int, int64, bool) {
	deadline := nowUnix + int64(requested)
	effective := requested
	if inherited, ok := parseEnvDeadline(env); ok {
		if inherited <= nowUnix {
			return 0, inherited, true
		}
		if inherited < deadline {
			deadline = inherited
			effective = int(inherited - nowUnix)
		}
	}
	return effective, deadline, false
}

func parseEnvDeadline(env []string) (int64, bool) {
	var raw string
	found := false
	for _, kv := range env {
		if strings.HasPrefix(kv, "LIMIT_DEADLINE=") {
			raw = kv[len("LIMIT_DEADLINE="):]
			found = true
		}
	}
	if !found || raw == "" {
		return 0, false
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] < '0' || raw[i] > '9' {
			return 0, false
		}
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || v <= 0 {
		return 0, false
	}
	return v, true
}

func withDeadlineEnv(env []string, deadline int64) []string {
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if !strings.HasPrefix(kv, "LIMIT_DEADLINE=") {
			out = append(out, kv)
		}
	}
	return append(out, "LIMIT_DEADLINE="+strconv.FormatInt(deadline, 10))
}
