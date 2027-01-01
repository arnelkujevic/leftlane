// Package check runs the kit's offline suites, never a project's own checks.
package check

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/arnelkujevic/leftlane/internal/limit"
	"github.com/arnelkujevic/leftlane/internal/policy"
)

// SourceID is set only by the kit build in scripts/check.sh.
var SourceID string

func suites() ([]string, error) {
	files, err := os.ReadDir("tests")
	if err != nil {
		return nil, err
	}
	names := []string{"verify", "land", "stop", "upkeep"}
	for _, f := range files {
		name, ok := strings.CutSuffix(f.Name(), ".test.sh")
		if !ok || name == "agents" || strings.HasPrefix(f.Name(), ".") {
			continue
		}
		if name == "" || strings.ContainsAny(name, "\r\n\t") {
			return nil, fmt.Errorf("invalid suite name %q", name)
		}
		names = append(names, name)
	}
	slices.Sort(names)
	return slices.Compact(names), nil
}

type result struct {
	start, end time.Time
	code       int
	log        string
}

func run(names []string, seconds int, cli, dir, timing string, out io.Writer) error {
	results := make([]result, len(names))
	var wg sync.WaitGroup
	for i, name := range names {
		log, err := os.CreateTemp(dir, "suite-")
		if err != nil {
			wg.Wait()
			return err
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer log.Close()
			env := slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "LEFTLANE_TIMINGS=") })
			if name == "verify" && timing != "" {
				env = append(env, "LEFTLANE_TIMINGS="+timing)
			}
			args := []string{"sh", "tests/" + name + ".test.sh"}
			if name == "context" { env = append(env, "UPKEEP_CLI="+cli) }
			if name == "drill" || name == "land" || name == "policy" || name == "upkeep" {
				args = append(args, cli)
			}
			r := &results[i]
			r.log = log.Name()
			r.start = time.Now()
			r.code = limit.Run(seconds, args, limit.Options{Env: env, Stdout: log, Stderr: log})
			r.end = time.Now()
		}()
	}
	wg.Wait()
	var rows bytes.Buffer
	failed := false
	for i, name := range names {
		r := results[i]
		data, err := os.ReadFile(r.log)
		if err != nil {
			return err
		}
		if _, err := out.Write(data); err != nil {
			return err
		}
		count := 0
		for line := range bytes.Lines(data) {
			if bytes.HasPrefix(line, []byte("ok")) {
				count++
			}
		}
		if r.code != 0 || count == 0 {
			fmt.Fprintf(out, "%s.test.sh is red\n", name)
			failed = true
		}
		if timing != "" {
			start, end := r.start.UnixMilli(), r.end.UnixMilli()
			fmt.Fprintf(&rows, "%s\t%.3f\t%.3f\t%.3f\t%d\t%d\t1\n", name, float64(start)/1000, float64(end)/1000, float64(end-start)/1000, r.code, count)
		}
	}
	if timing != "" {
		f, err := os.OpenFile(filepath.Join(timing, "suites.tsv"), os.O_WRONLY|os.O_APPEND, 0)
		if err != nil {
			return err
		}
		_, err = rows.WriteTo(f)
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return err
		}
	}
	if failed {
		return fmt.Errorf("suite failures")
	}
	return nil
}

// Run executes the test phase of scripts/check.sh using its freshly built CLI.
func Run(current string, out io.Writer) error {
	if SourceID == "" || SourceID != current {
		return fmt.Errorf("stale executable. Rebuild with sh scripts/check.sh")
	}
	if err := policy.Render(false, out); err != nil {
		return err
	}
	data, err := os.ReadFile("scripts/policy.json")
	if err != nil {
		return err
	}
	var config struct{ Seconds struct{ Suite int } }
	if err := json.Unmarshal(data, &config); err != nil {
		return err
	}
	if config.Seconds.Suite <= 0 || config.Seconds.Suite > int((1<<63-1)/time.Second) {
		return fmt.Errorf("invalid suite timeout")
	}
	names, err := suites()
	if err != nil {
		return err
	}
	cli, err := os.Executable()
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "leftlane-check-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	return run(names, config.Seconds.Suite, cli, dir, os.Getenv("LEFTLANE_TIMINGS"), out)
}
