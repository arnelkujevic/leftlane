package runner

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	countImportantRe = regexp.MustCompile(`(?i)\b(\d+)[ \t]+Important\b`)
	findingsParensRe = regexp.MustCompile(`(?m)^\W*\d+\s+findings?\s*\(([^)]*)\)`)
	nitOrPreRe       = regexp.MustCompile(`(?i)\d+ (?:Nit|Pre-existing)`)
	importantLineRe  = regexp.MustCompile(`(?m)^\W*(?:\d+[.)]\W*)?Important\b|[\[(` + "`" + `*]Important\b`)

	secTailStr        = `(?:\s+(?:findings?|issues?|items?))?[\]\)\x60*_\s]*(?:(?:[:\-]|–|—)[\]\)\x60*_\s]*\d+(?:\s+(?:findings?|issues?|items?))?|\(\s*\d+(?:\s+(?:findings?|issues?|items?))?\s*\))?[\]\)\x60*_:]*\s*$`
	headingRe         = regexp.MustCompile(`^(#{1,6})\s+(.*)$`)
	secImportantRe    = regexp.MustCompile(`(?i)^[\[\(\x60*_\s]*Important` + secTailStr)
	secOtherRe        = regexp.MustCompile(`(?i)^[\[\(\x60*_\s]*(?:Nits?|Pre-existing)` + secTailStr)
	headImportantRe   = regexp.MustCompile(`(?i)^[\[\(\x60*_\s]*Important\b`)
	headOtherRe       = regexp.MustCompile(`(?i)^[\[\(\x60*_\s]*(?:Nit|Pre-existing)\b`)
	standaloneSevRe   = regexp.MustCompile(`(?i)^\W*(Important|Nit|Pre-existing)\W*$`)
	numItemRe         = regexp.MustCompile(`^\d+[.)]\s+\S`)
	bulItemRe         = regexp.MustCompile(`^[-*+]\s+\S`)
	sevStartRe        = regexp.MustCompile(`(?i)^(?:[\[\(\x60*_]+(?:Important|Nit|Pre-existing)\b[\]\)\x60*_:]*|(?:Important|Nit|Pre-existing)\s*(?::|–|—|-\s))`)
	bulSevRe          = regexp.MustCompile(`(?i)^[-*+]\s+[\[\(\x60*_\s]*(?:Important|Nit|Pre-existing)\b`)
	stripListPfxRe    = regexp.MustCompile(`^(?:\d+[.)]|[-*+])\s+`)
	inlineImportantRe = regexp.MustCompile(`(?i)[\[\(\x60*]Important\b`)
	inlineOtherRe     = regexp.MustCompile(`(?i)[\[\(\x60*](?:Nit|Pre-existing)\b`)
	fenceStartRe      = regexp.MustCompile("^\\s*```")
	multiSpaceRe      = regexp.MustCompile(`[ \t]+`)
	spacesAroundNLRe  = regexp.MustCompile(` *\n *`)
	multiNLRe         = regexp.MustCompile(`\n{2,}`)
	wordImportantRe   = regexp.MustCompile(`(?i)\bImportant\b`)
	wordOtherRe       = regexp.MustCompile(`(?i)\b(?:Nit|Pre-existing)\b`)
	stripSecondLookRe = regexp.MustCompile(`^\s*## Second look\s*\n`)
	stripKeyPfxRe     = regexp.MustCompile(`^\s*(?:\d+[.)]|[-*+])\s+`)
)

// HasImportant reports whether a reviewer answer contains any Important finding,
// matching scripts/upkeep.sh has_important.
func HasImportant(reviewText string) bool {
	if m := countImportantRe.FindStringSubmatch(reviewText); m != nil {
		n, err := strconv.Atoi(m[1])
		return err == nil && n > 0
	}
	if m := findingsParensRe.FindStringSubmatch(reviewText); m != nil {
		if !wordImportantRe.MatchString(m[1]) && nitOrPreRe.MatchString(m[1]) {
			return false
		}
	}
	return importantLineRe.MatchString(reviewText)
}

// ImportantFindings extracts and deduplicates Important findings from a
// reviewer response, matching scripts/upkeep.sh important_findings.
func ImportantFindings(reviewText string) string {
	raw := stripSecondLookRe.ReplaceAllString(reviewText, "")
	raw = strings.TrimSpace(raw)

	section := ""
	secLevel := 0.0
	curSev := ""
	curText := ""
	curKind := ""
	inFence := false
	var important []string

	flush := func() {
		if curSev == "important" {
			trimmed := strings.TrimSpace(curText)
			if trimmed != "" {
				important = append(important, trimmed)
			}
		}
		curSev, curText, curKind = "", "", ""
	}
	classify := func(line string) string {
		body := stripListPfxRe.ReplaceAllString(line, "")
		if headImportantRe.MatchString(body) {
			return "important"
		}
		if headOtherRe.MatchString(body) {
			return "other"
		}
		if section != "" {
			return section
		}
		if inlineImportantRe.MatchString(body) {
			return "important"
		}
		if inlineOtherRe.MatchString(body) {
			return "other"
		}
		return ""
	}

	for _, line := range strings.Split(raw, "\n") {
		if inFence {
			if curSev != "" {
				curText += "\n" + line
			}
			if fenceStartRe.MatchString(line) {
				inFence = false
			}
			continue
		}
		if fenceStartRe.MatchString(line) {
			inFence = true
			if curSev != "" {
				if curText != "" {
					curText += "\n"
				}
				curText += line
			}
			continue
		}
		if m := headingRe.FindStringSubmatch(line); m != nil {
			lvl := float64(len(m[1]))
			h := m[2]
			flush()
			switch {
			case secImportantRe.MatchString(h):
				section, secLevel = "important", lvl
			case secOtherRe.MatchString(h):
				section, secLevel = "other", lvl
			case headImportantRe.MatchString(h):
				curSev, curText, curKind = "important", line, "heading"
			case headOtherRe.MatchString(h):
				curSev, curText, curKind = "other", line, "heading"
			case secLevel > 0 && lvl > secLevel:
				curSev = classify(h)
				if curSev != "" {
					curText = line
					curKind = "heading"
				}
			case wordImportantRe.MatchString(h) && !wordOtherRe.MatchString(h):
				section, secLevel = "important", lvl
			case wordOtherRe.MatchString(h):
				section, secLevel = "other", lvl
			default:
				section, secLevel = "", 0
			}
			continue
		}
		if m := standaloneSevRe.FindStringSubmatch(line); m != nil {
			flush()
			if strings.ToLower(m[1]) == "important" {
				section = "important"
			} else {
				section = "other"
			}
			secLevel = 0.5
			continue
		}
		isNum := numItemRe.MatchString(line)
		isBul := bulItemRe.MatchString(line)
		isSev := sevStartRe.MatchString(line)
		if isBul && (curKind == "num" || curKind == "heading") && !bulSevRe.MatchString(line) {
			if curSev != "" {
				curText += "\n" + line
			}
			continue
		}
		if isNum || isBul || isSev {
			flush()
			curSev = classify(line)
			if curSev != "" {
				curText = line
				switch {
				case isNum:
					curKind = "num"
				case isBul:
					curKind = "bullet"
				default:
					curKind = ""
				}
			}
			continue
		}
		if strings.TrimSpace(line) == "" {
			if curKind != "" {
				if curSev != "" {
					curText += "\n"
				}
			} else {
				flush()
			}
			continue
		}
		if curSev != "" {
			curText += "\n" + line
		} else if section == "important" {
			curSev = "important"
			curText = line
		}
	}
	flush()

	seen := make(map[string]bool)
	var uniq []string
	for _, item := range important {
		key := stripKeyPfxRe.ReplaceAllString(item, "")
		key = multiSpaceRe.ReplaceAllString(key, " ")
		key = spacesAroundNLRe.ReplaceAllString(key, "\n")
		key = multiNLRe.ReplaceAllString(key, "\n")
		key = strings.TrimSpace(key)
		if seen[key] {
			continue
		}
		seen[key] = true
		uniq = append(uniq, item)
	}
	if len(uniq) > 0 {
		return strings.Join(uniq, "\n\n") + "\n"
	}
	return raw + "\n"
}
