package dist

import (
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// GeneratePin writes the version and platform digests from a complete release manifest.
func GeneratePin(version string, sums []byte) ([]byte, error) {
	if !validVersion.MatchString(version) {
		return nil, fmt.Errorf("invalid version %q", version)
	}
	byName, err := parseSums(version, sums)
	if err != nil {
		return nil, err
	}
	var pin strings.Builder
	fmt.Fprintf(&pin, "version=%s\n", version)
	for _, target := range releaseTargets {
		name := fmt.Sprintf("leftlane-%s-%s-%s", version, target.OS, target.Arch)
		fmt.Fprintf(&pin, "%s-%s=%s\n", target.OS, target.Arch, byName[name])
	}
	return []byte(pin.String()), nil
}

// WritePin atomically writes a pin file derived from SHA256SUMS.
func WritePin(version, sumsPath, outputPath string) error {
	sums, err := os.ReadFile(sumsPath)
	if err != nil {
		return err
	}
	pin, err := GeneratePin(version, sums)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(outputPath), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(outputPath), ".leftlane-pin-")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()
	err = tmp.Chmod(0o644)
	if err == nil {
		_, err = tmp.Write(pin)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmpPath, outputPath)
}

func parseSums(version string, sums []byte) (map[string]string, error) {
	expected := make(map[string]struct{}, len(releaseTargets))
	for _, target := range releaseTargets {
		expected[fmt.Sprintf("leftlane-%s-%s-%s", version, target.OS, target.Arch)] = struct{}{}
	}
	byName := make(map[string]string, len(expected))
	for _, line := range strings.Split(strings.TrimSpace(string(sums)), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			return nil, fmt.Errorf("invalid SHA256SUMS line %q", line)
		}
		name := fields[1]
		if _, ok := expected[name]; !ok {
			return nil, fmt.Errorf("unexpected release asset %q", name)
		}
		if _, exists := byName[name]; exists {
			return nil, fmt.Errorf("duplicate release asset %q", name)
		}
		digest := strings.ToLower(fields[0])
		decoded, err := hex.DecodeString(digest)
		if err != nil || len(decoded) != 32 {
			return nil, fmt.Errorf("invalid SHA-256 for %s", name)
		}
		byName[name] = digest
	}
	if len(byName) != len(expected) {
		return nil, fmt.Errorf("release manifest has %d assets, want %d", len(byName), len(expected))
	}
	return byName, nil
}
