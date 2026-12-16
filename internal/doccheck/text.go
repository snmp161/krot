package doccheck

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	inlineCodePattern = regexp.MustCompile("`[^`]+`")
	linkPattern       = regexp.MustCompile(`\]\(([^)]+)\)`)
	usageFlagPattern  = regexp.MustCompile(`--[a-z0-9-]+`)
	exitCodePattern   = regexp.MustCompile(`(?m)^[ \t]*(0|1|2|3|4|5|6|7|10)[ \t]`)
	manFlagPattern    = regexp.MustCompile(`\\-\\-[a-z0-9-]+`)
)

func checkMarkdown(source, translated string) error {
	var failures []error
	if got, want := headingLevels(translated), headingLevels(source); got != want {
		failures = append(failures, fmt.Errorf("heading structure differs"))
	}
	if got, want := tableShapes(translated), tableShapes(source); got != want {
		failures = append(failures, fmt.Errorf("table structure differs"))
	}
	if got, want := inlineCode(translated), inlineCode(source); got != want {
		failures = append(failures, fmt.Errorf("inline code differs"))
	}
	if got, want := technicalCodeLines(translated), technicalCodeLines(source); got != want {
		failures = append(failures, fmt.Errorf("command or configuration content differs"))
	}
	if got, want := externalLinks(translated), externalLinks(source); got != want {
		failures = append(failures, fmt.Errorf("external links differ"))
	}
	return errors.Join(failures...)
}

func headingLevels(text string) string {
	var out strings.Builder
	fenced := false
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			fenced = !fenced
			continue
		}
		if fenced || !strings.HasPrefix(trimmed, "#") {
			continue
		}
		level := len(trimmed) - len(strings.TrimLeft(trimmed, "#"))
		if level > 6 || len(trimmed) == level || trimmed[level] != ' ' {
			continue
		}
		out.WriteString(strconv.Itoa(level))
	}
	return out.String()
}

func tableShapes(text string) string {
	var out strings.Builder
	fenced := false
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			fenced = !fenced
			continue
		}
		if !fenced && strings.HasPrefix(trimmed, "|") {
			out.WriteString(strings.Repeat("|", strings.Count(trimmed, "|")))
			out.WriteByte('\n')
		}
	}
	return out.String()
}

func inlineCode(text string) string {
	set := map[string]struct{}{}
	fenced := false
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fenced = !fenced
			continue
		}
		if !fenced {
			for _, value := range inlineCodePattern.FindAllString(line, -1) {
				set[value] = struct{}{}
			}
		}
	}
	values := make([]string, 0, len(set))
	for value := range set {
		values = append(values, value)
	}
	sort.Strings(values)
	return strings.Join(values, "\n")
}

func technicalCodeLines(text string) string {
	var out []string
	language := ""
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			if language == "" {
				language = strings.TrimPrefix(trimmed, "```")
			} else {
				language = ""
			}
			continue
		}
		if language != "sh" && language != "ini" || trimmed == "" {
			continue
		}
		if language == "sh" {
			if strings.HasPrefix(trimmed, "#") {
				continue
			}
			if comment := strings.Index(trimmed, " #"); comment >= 0 {
				trimmed = strings.TrimSpace(trimmed[:comment])
			}
		} else if strings.HasPrefix(trimmed, "#") && !strings.HasPrefix(trimmed, "# krot:") && !strings.HasPrefix(trimmed, "#~") {
			continue
		}
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return strings.Join(out, "\n")
}

func externalLinks(text string) string {
	var out []string
	for _, match := range linkPattern.FindAllStringSubmatch(text, -1) {
		target := match[1]
		if strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") {
			out = append(out, target)
		}
	}
	return strings.Join(out, "\n")
}

func usageTokens(text string) string {
	counts := map[string]int{}
	for _, token := range usageFlagPattern.FindAllString(text, -1) {
		counts[token]++
	}
	keys := make([]string, 0, len(counts))
	for token := range counts {
		keys = append(keys, token)
	}
	sort.Strings(keys)
	var out strings.Builder
	for _, token := range keys {
		out.WriteString(token + "=" + strconv.Itoa(counts[token]) + "\n")
	}
	return out.String()
}

func exitCodes(text string) string {
	matches := exitCodePattern.FindAllStringSubmatch(text, -1)
	codes := make([]string, len(matches))
	for i, match := range matches {
		codes[i] = match[1]
	}
	return strings.Join(codes, ",")
}

func checkMan(source, translated string) error {
	var failures []error
	if got, want := roffStructure(translated), roffStructure(source); got != want {
		failures = append(failures, fmt.Errorf("roff section structure differs"))
	}
	if got, want := countedPattern(manFlagPattern, translated), countedPattern(manFlagPattern, source); got != want {
		failures = append(failures, fmt.Errorf("roff CLI flags differ"))
	}
	return errors.Join(failures...)
}

func roffStructure(text string) string {
	var out strings.Builder
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, ".SH") || strings.HasPrefix(trimmed, ".TP") {
			out.WriteString(trimmed[:3] + "\n")
		}
	}
	return out.String()
}

func countedPattern(pattern *regexp.Regexp, text string) string {
	counts := map[string]int{}
	for _, value := range pattern.FindAllString(text, -1) {
		counts[value]++
	}
	keys := make([]string, 0, len(counts))
	for value := range counts {
		keys = append(keys, value)
	}
	sort.Strings(keys)
	var out strings.Builder
	for _, value := range keys {
		out.WriteString(value + "=" + strconv.Itoa(counts[value]) + "\n")
	}
	return out.String()
}

func errorsJoin(failures []error) error {
	return errors.Join(failures...)
}
