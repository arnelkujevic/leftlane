package verify

import (
	"bytes"
	"encoding/json"
	"fmt"
)

type securitySetting struct {
	Status string `json:"status"`
}

type repositorySecurity struct {
	SecurityAndAnalysis struct {
		SecretScanning            *securitySetting `json:"secret_scanning"`
		SecretScanningPushProtect *securitySetting `json:"secret_scanning_push_protection"`
	} `json:"security_and_analysis"`
}

func (s *session) teamSecurity(base string, repoData []byte) {
	clear, disabled, unknown := 0, 0, 0
	state := func(label, value string) {
		switch value {
		case "enabled":
			s.ok(label)
			clear++
		case "disabled":
			s.fail(label+": disabled", "")
			disabled++
		default:
			fmt.Fprintf(s.stdout, "unverified  %s: unknown or unavailable\n", label)
			s.bad++
			unknown++
		}
	}

	scanData, _, scanRC := s.api(base + "/code-scanning/default-setup")
	scanState := "unknown"
	if scanRC == 0 {
		var result struct {
			State string `json:"state"`
		}
		if json.Unmarshal(scanData, &result) == nil {
			switch result.State {
			case "configured":
				scanState = "enabled"
			case "not-configured":
				scanState = "disabled"
			}
		}
	}
	if scanState == "unknown" {
		analyses, _, rc := s.api(base + "/code-scanning/analyses?per_page=1")
		var rows []json.RawMessage
		if rc == 0 && json.Unmarshal(analyses, &rows) == nil && len(rows) > 0 {
			scanState = "enabled"
		}
	}
	state("code scanning setup", scanState)

	var repo repositorySecurity
	if json.Unmarshal(repoData, &repo) == nil {
		status := func(setting *securitySetting) string {
			if setting == nil {
				return "unknown"
			}
			return setting.Status
		}
		state("secret scanning alerts", status(repo.SecurityAndAnalysis.SecretScanning))
		state("secret scanning push protection", status(repo.SecurityAndAnalysis.SecretScanningPushProtect))
	} else {
		state("secret scanning alerts", "unknown")
		state("secret scanning push protection", "unknown")
	}

	checkEndpoint := func(label, endpoint string, private bool) {
		_, errText, rc := s.api(base + "/" + endpoint)
		if rc == 0 {
			state(label, "enabled")
		} else if !private && bytes.Contains(bytes.ToLower(errText), []byte("http 404")) {
			state(label, "disabled")
		} else {
			state(label, "unknown")
		}
	}
	checkEndpoint("Dependabot alerts", "vulnerability-alerts", false)
	checkEndpoint("Dependabot security updates", "automated-security-fixes", false)
	checkEndpoint("private vulnerability reporting", "private-vulnerability-reporting", true)
	fmt.Fprintf(s.stdout, "Security posture: 6 probes (%d clear, %d disabled, %d unverified)\n", clear, disabled, unknown)
}
