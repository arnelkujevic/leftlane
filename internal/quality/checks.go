package quality

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const (
	deadcodeBaselinePath = ".quality/deadcode-baseline.txt"
	maxTrackedFileBytes  = 200_000
)

type lintLimits struct {
	complexity int
	function   int
	file       int
}

// CheckFileSizes rejects tracked non-assets above 200 KB.
func CheckFileSizes(input io.Reader, root string, output io.Writer) error {
	paths, err := readNULPaths(input)
	if err != nil {
		return err
	}
	checked := 0
	var large []string
	for _, path := range paths {
		clean := filepath.ToSlash(path)
		if clean == "assets" || strings.HasPrefix(clean, "assets/") {
			continue
		}
		info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(path)))
		if err != nil {
			return fmt.Errorf("stat tracked file %s: %w", path, err)
		}
		checked++
		if info.Size() > maxTrackedFileBytes {
			large = append(large, fmt.Sprintf("%s (%d bytes)", clean, info.Size()))
		}
	}
	if len(large) > 0 {
		sort.Strings(large)
		return errors.New("tracked files exceed 200 KB outside assets:\n" + strings.Join(large, "\n"))
	}
	_, err = fmt.Fprintf(output, "file size: %d tracked non-assets are at most 200 KB\n", checked)
	return err
}

// CheckDeadcode allows the observed dead functions only while they are baselined.
func CheckDeadcode(input io.Reader, root string, output io.Writer) error {
	observed, err := readSet(input)
	if err != nil {
		return err
	}
	baseline, err := readSetFile(filepath.Join(root, deadcodeBaselinePath), false)
	if err != nil {
		return err
	}
	var newFunctions []string
	for function := range observed {
		if _, ok := baseline[function]; !ok {
			newFunctions = append(newFunctions, function)
		}
	}
	if len(newFunctions) > 0 {
		sort.Strings(newFunctions)
		return errors.New("deadcode functions outside baseline:\n" + strings.Join(newFunctions, "\n"))
	}
	_, err = fmt.Fprintf(output, "deadcode: %d remaining functions from a %d-function baseline\n", len(observed), len(baseline))
	return err
}

// CheckProtected checks policy files and baseline growth against a base checkout.
func CheckProtected(baseDir, root string, output io.Writer) error {
	currentConfig, err := os.ReadFile(filepath.Join(root, ".golangci.yml"))
	if err != nil {
		return fmt.Errorf("read .golangci.yml: %w", err)
	}
	current, err := parseLintLimits(string(currentConfig))
	if err != nil {
		return err
	}
	var problems []string
	baseConfigPath := filepath.Join(baseDir, ".golangci.yml")
	if baseConfig, err := os.ReadFile(baseConfigPath); err == nil {
		previous, err := parseLintLimits(string(baseConfig))
		if err != nil {
			problems = append(problems, "base "+err.Error())
		} else {
			if normalizeLintConfig(string(baseConfig)) != normalizeLintConfig(string(currentConfig)) {
				problems = append(problems, "golangci config changed outside stricter numeric thresholds")
			}
			problems = append(problems, compareLimit("gocyclo", current.complexity, previous.complexity)...)
			problems = append(problems, compareLimit("funlen", current.function, previous.function)...)
			problems = append(problems, compareLimit("revive file-length-limit", current.file, previous.file)...)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		problems = append(problems, "read base .golangci.yml: "+err.Error())
	}
	for _, name := range []string{deadcodeBaselinePath, execExceptionsPath} {
		currentSet, err := readSetFile(filepath.Join(root, name), true)
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		baseSet, err := readSetFile(filepath.Join(baseDir, name), true)
		if err != nil {
			problems = append(problems, "read base "+name+": "+err.Error())
			continue
		}
		if _, err := os.Stat(filepath.Join(baseDir, name)); errors.Is(err, os.ErrNotExist) {
			continue
		}
		for entry := range currentSet {
			if _, ok := baseSet[entry]; !ok {
				problems = append(problems, name+" added protected entry: "+entry)
			}
		}
	}
	if len(problems) > 0 {
		sort.Strings(problems)
		return errors.New("quality protection:\n" + strings.Join(problems, "\n"))
	}
	_, err = fmt.Fprintln(output, "quality protection: config and baselines are not loosened")
	return err
}

func parseLintLimits(config string) (lintLimits, error) {
	for _, required := range []string{
		`version: "2"`, "  default: none", "    - errcheck", "    - staticcheck", "    - unused",
		"    - exhaustive", "    - gochecksumtype", "    - gocyclo", "    - funlen", "    - dupl",
		"    - revive", "    - nolintlint", "      require-explanation: true", "      require-specific: true",
	} {
		if !hasExactLine(config, required) {
			return lintLimits{}, fmt.Errorf("golangci config requires %q", required)
		}
	}
	if strings.Contains(config, "exclude-rules:") || strings.Contains(config, "exclusions:") {
		return lintLimits{}, errors.New("golangci config cannot add linter exclusions")
	}
	complexity, err := uniqueInt(config, "min-complexity:")
	if err != nil || complexity > 15 {
		return lintLimits{}, fmt.Errorf("gocyclo min-complexity must be at most 15")
	}
	function, err := uniqueInt(config, "lines:")
	if err != nil || function > 80 {
		return lintLimits{}, fmt.Errorf("funlen lines must be at most 80")
	}
	file, err := uniqueInt(config, "max:")
	if err != nil || file > 500 {
		return lintLimits{}, fmt.Errorf("revive file-length-limit must be at most 500")
	}
	return lintLimits{complexity: complexity, function: function, file: file}, nil
}

func normalizeLintConfig(config string) string {
	patterns := []string{
		`(?m)^([ \t]*min-complexity:[ \t]*)[0-9]+([ \t]*)$`,
		`(?m)^([ \t]*lines:[ \t]*)[0-9]+([ \t]*)$`,
		`(?m)^([ \t]*(?:- )?max:[ \t]*)[0-9]+([ \t]*)$`,
	}
	for _, pattern := range patterns {
		config = regexp.MustCompile(pattern).ReplaceAllString(config, "$1<limit>$2")
	}
	return config
}

func compareLimit(name string, current, previous int) []string {
	if current <= previous {
		return nil
	}
	return []string{fmt.Sprintf("%s threshold loosened from %d to %d", name, previous, current)}
}

func hasExactLine(text, wanted string) bool {
	for _, line := range strings.Split(text, "\n") {
		if line == wanted {
			return true
		}
	}
	return false
}

func uniqueInt(text, key string) (int, error) {
	var value int
	found := 0
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		line = strings.TrimPrefix(line, "- ")
		if !strings.HasPrefix(line, key) {
			continue
		}
		found++
		parsed, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, key)))
		if err != nil {
			return 0, err
		}
		value = parsed
	}
	if found != 1 {
		return 0, fmt.Errorf("expected one %s setting", key)
	}
	return value, nil
}

func readNULPaths(input io.Reader) ([]string, error) {
	raw, err := io.ReadAll(input)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, path := range bytes.Split(raw, []byte{0}) {
		if len(path) > 0 {
			paths = append(paths, string(path))
		}
	}
	sort.Strings(paths)
	return paths, nil
}

func readSet(input io.Reader) (map[string]struct{}, error) {
	set := make(map[string]struct{})
	data, err := io.ReadAll(input)
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			set[line] = struct{}{}
		}
	}
	return set, nil
}

func readSetFile(path string, optional bool) (map[string]struct{}, error) {
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) && optional {
		return map[string]struct{}{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	set, readErr := readSet(file)
	closeErr := file.Close()
	if readErr != nil {
		return nil, readErr
	}
	if closeErr != nil {
		return nil, fmt.Errorf("close %s: %w", path, closeErr)
	}
	return set, nil
}
