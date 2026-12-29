//go:build unix

package runner

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// ReceiptHeader matches the 9 columns of .git/upkeep-runs.tsv.
const ReceiptHeader = "utc\tjob\tnumber\toutcome\tseconds\tfirst_seconds\treview_seconds\timportant\tkept\n"

// Receipt holds sanitized run metadata (no raw prompts, diffs, or credentials).
type Receipt struct {
	UTC           time.Time
	Job           string
	Number        string
	Outcome       string
	Seconds       int64
	FirstSeconds  int64
	ReviewSeconds int64
	Important     string
	Kept          string
}

func sanitizeField(s string) string {
	r := strings.NewReplacer("\t", " ", "\r", " ", "\n", " ")
	return r.Replace(s)
}

// RecordReceipt appends one sanitized receipt row to path under an exclusive flock.
func RecordReceipt(path string, rec Receipt) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if fi.Size() == 0 {
		if _, err := f.WriteString(ReceiptHeader); err != nil {
			return err
		}
	}
	ts := rec.UTC.UTC().Format("2006-01-02T15:04:05Z")
	line := fmt.Sprintf("%s\t%s\t%s\t%s\t%d\t%d\t%d\t%s\t%s\n",
		ts,
		sanitizeField(rec.Job),
		sanitizeField(rec.Number),
		sanitizeField(rec.Outcome),
		rec.Seconds,
		rec.FirstSeconds,
		rec.ReviewSeconds,
		sanitizeField(rec.Important),
		sanitizeField(rec.Kept),
	)
	_, err = f.WriteString(line)
	return err
}

// SummarizeReceipts reads path under a shared flock and returns the raw table
// followed by the summary line matching `scripts/upkeep.sh runs`.
func SummarizeReceipts(path string) (string, error) {
	var raw string
	opened, found, kept := 0, 0, 0
	var secs []float64
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "0 runs, 0 opened, 0 Important found, 0 repairs kept, median 0 seconds\n", nil
		}
		return "", err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_SH); err != nil {
		return "", err
	}
	defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	raw = string(data)
	for i, line := range strings.Split(strings.TrimSuffix(raw, "\n"), "\n") {
		if i == 0 || line == "" {
			continue
		}
		row := strings.Split(line, "\t")
		if len(row) < 9 {
			continue
		}
		if row[3] == "opened" {
			opened++
		}
		if row[7] == "yes" {
			found++
		}
		if row[8] == "yes" {
			kept++
		}
		if v, err := strconv.ParseFloat(row[4], 64); err == nil {
			secs = append(secs, v)
		}
	}
	slices.Sort(secs)
	median := 0.0
	if n := len(secs); n > 0 {
		median = (secs[(n-1)/2] + secs[n/2]) / 2
	}
	return raw + fmt.Sprintf("%d runs, %d opened, %d Important found, %d repairs kept, median %g seconds\n",
		len(secs), opened, found, kept, median), nil
}
