package ticket

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	mandatoryHeadingRe = regexp.MustCompile(`(?i)^#{1,6}[ \t]+(?:The epic is )?(Done when|Do not touch)\b`)
	anyHeadingRe       = regexp.MustCompile(`^(#{1,6})[ \t]+(.+?)[ \t]*\r?\n?$`)
	backtickFenceRe    = regexp.MustCompile("^([ \\t]*)(`{3,})[^`]*$")
	tildeFenceRe       = regexp.MustCompile(`^([ \t]*)(~{3,})`)
)

// TrimUTF8 truncates s to at most maxBytes without splitting a UTF-8 rune.
func TrimUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && (s[cut]&0xC0) == 0x80 {
		cut--
	}
	return s[:cut]
}

type bodyChunk struct {
	mandatory bool
	name      string
	text      string
}

func splitLinesKeepNewline(s string) []string {
	if s == "" {
		return nil
	}
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			out = append(out, s[start:i+1])
			start = i + 1
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

func ucfirstLower(s string) string {
	low := strings.ToLower(s)
	if low == "" {
		return ""
	}
	return strings.ToUpper(low[:1]) + low[1:]
}

func isClosingFence(line string, ch byte, minLen int) bool {
	i := 0
	for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	count := 0
	for i < len(line) && line[i] == ch {
		count++
		i++
	}
	if count < minLen {
		return false
	}
	for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	if i < len(line) && line[i] == '\r' {
		i++
	}
	if i < len(line) && line[i] == '\n' {
		i++
	}
	return i == len(line)
}

func hasNonSpace(s string) bool {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case ' ', '\t', '\n', '\r', '\f', '\v':
		default:
			return true
		}
	}
	return false
}

// FitIssueBody fits raw issue markdown into budget bytes while preserving
// mandatory "Done when" and "Do not touch" sections (even after an unclosed
// markdown fence). Returns *TooLongError if mandatory sections cannot fit.
func FitIssueBody(raw []byte, budget, issue int) ([]byte, error) {
	if budget < 0 {
		return nil, fmt.Errorf("invalid budget %d", budget)
	}
	body := string(raw)
	if len(body) <= budget {
		return raw, nil
	}

	var chunks []bodyChunk
	curMandatory := false
	curName := ""
	curLevel := 0
	var curText strings.Builder
	flush := func() {
		if curText.Len() == 0 {
			return
		}
		chunks = append(chunks, bodyChunk{
			mandatory: curMandatory,
			name:      curName,
			text:      curText.String(),
		})
		curText.Reset()
	}

	var fenceCh byte
	fenceLen := 0
	for _, line := range splitLinesKeepNewline(body) {
		must := ""
		if m := mandatoryHeadingRe.FindStringSubmatch(line); m != nil {
			must = ucfirstLower(m[1])
		}
		// Break out of unclosed code fences when a mandatory heading appears.
		if must != "" {
			fenceCh = 0
		}
		if fenceCh != 0 {
			curText.WriteString(line)
			if isClosingFence(line, fenceCh, fenceLen) {
				fenceCh = 0
			}
			continue
		}
		if m := backtickFenceRe.FindStringSubmatch(line); m != nil {
			fenceCh = '`'
			fenceLen = len(m[2])
			curText.WriteString(line)
			continue
		}
		if m := tildeFenceRe.FindStringSubmatch(line); m != nil {
			fenceCh = '~'
			fenceLen = len(m[2])
			curText.WriteString(line)
			continue
		}
		if m := anyHeadingRe.FindStringSubmatch(line); m != nil {
			lvl := len(m[1])
			if must != "" {
				flush()
				curMandatory = true
				curName = must
				curLevel = lvl
				curText.WriteString(line)
				continue
			}
			if curMandatory && lvl <= curLevel {
				flush()
				curMandatory = false
				curName = ""
				curLevel = 0
				curText.WriteString(line)
				continue
			}
		}
		curText.WriteString(line)
	}
	flush()

	hasMandatory := false
	byName := make(map[string]int)
	var order []string
	mandatoryBytes := 0
	for _, c := range chunks {
		if !c.mandatory {
			continue
		}
		hasMandatory = true
		if _, ok := byName[c.name]; !ok {
			order = append(order, c.name)
		}
		byName[c.name] += len(c.text)
		mandatoryBytes += len(c.text)
	}
	if !hasMandatory {
		return []byte(TrimUTF8(body, budget) + "\n[truncated]\n"), nil
	}

	const noticeOmit = "[... omitted ...]\n\n"
	const noticeCut = "\n[... omitted ...]\n\n"
	isNonBlank := make(map[int]bool)
	var minCost []int
	minProse := 0
	for i, c := range chunks {
		if !c.mandatory && hasNonSpace(c.text) {
			isNonBlank[i] = true
			cost := len(c.text)
			if len(noticeOmit) < cost {
				cost = len(noticeOmit)
			}
			minCost = append(minCost, cost)
			minProse += cost
		}
	}
	if mandatoryBytes+minProse > budget {
		var over []string
		for _, name := range order {
			if byName[name] > budget {
				over = append(over, name)
			}
		}
		if len(over) == 1 {
			return nil, &TooLongError{
				Msg: fmt.Sprintf("issue #%d: %q section (%d bytes) exceeds %d-byte budget", issue, over[0], byName[over[0]], budget),
			}
		}
		parts := make([]string, 0, len(order))
		for _, name := range order {
			parts = append(parts, fmt.Sprintf("%q (%d bytes)", name, byName[name]))
		}
		if mandatoryBytes <= budget {
			return nil, &TooLongError{
				Msg: fmt.Sprintf("issue #%d: mandatory sections %s plus omission notice (%d bytes) exceed %d-byte budget", issue, strings.Join(parts, ", "), minProse, budget),
			}
		}
		return nil, &TooLongError{
			Msg: fmt.Sprintf("issue #%d: mandatory sections %s exceed %d-byte budget", issue, strings.Join(parts, ", "), budget),
		}
	}

	rem := budget - mandatoryBytes
	prosePos := 0
	var out strings.Builder
	for i, c := range chunks {
		if c.mandatory {
			out.WriteString(c.text)
			continue
		}
		if !isNonBlank[i] {
			reserve := 0
			for j := prosePos; j < len(minCost); j++ {
				reserve += minCost[j]
			}
			if len(c.text) <= rem-reserve {
				out.WriteString(c.text)
				rem -= len(c.text)
			}
			continue
		}
		reserve := 0
		for j := prosePos + 1; j < len(minCost); j++ {
			reserve += minCost[j]
		}
		prosePos++
		if len(c.text) <= rem-reserve {
			out.WriteString(c.text)
			rem -= len(c.text)
			continue
		}
		avail := rem - reserve - len(noticeCut)
		kept := ""
		if avail > 0 {
			kept = TrimUTF8(c.text, avail)
		}
		kept = strings.TrimRight(kept, "\n")
		if hasNonSpace(kept) {
			piece := kept + noticeCut
			out.WriteString(piece)
			rem -= len(piece)
		} else {
			n := noticeOmit
			if i == len(chunks)-1 {
				n = "[... omitted ...]\n"
			}
			out.WriteString(n)
			rem -= len(n)
		}
	}
	return []byte(out.String()), nil
}
