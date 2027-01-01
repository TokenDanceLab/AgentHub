package skills

import (
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"
)

type skillMeta struct {
	name          string
	description   string
	userInvocable bool
}

// parseSkillDocument parses the restricted YAML frontmatter subset used by
// SKILL.md: plain or quoted scalars, folded/literal blocks, and simple
// indented continuation lines. Unknown keys are ignored.
func parseSkillDocument(raw []byte) (skillMeta, string, error) {
	meta := skillMeta{userInvocable: true}
	text := strings.TrimPrefix(string(raw), "\ufeff")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	if !strings.HasPrefix(text, "---\n") && text != "---" {
		return meta, "", errors.New("SKILL.md must begin with YAML frontmatter")
	}
	rest := strings.TrimPrefix(text, "---")
	rest = strings.TrimPrefix(rest, "\n")
	lines := strings.Split(rest, "\n")
	end := -1
	for i, line := range lines {
		if strings.TrimRight(line, " \t") == "---" {
			end = i
			break
		}
	}
	if end < 0 {
		return meta, "", errors.New("SKILL.md frontmatter is not terminated")
	}
	front := lines[:end]
	body := strings.TrimLeft(strings.Join(lines[end+1:], "\n"), "\n")

	haveName, haveDescription := false, false
	haveUserInvocable, haveInvocationOnly := false, false
	userInvocable, invocationOnly := true, true
	for i := 0; i < len(front); i++ {
		line := front[i]
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if line[0] == ' ' || line[0] == '\t' {
			return meta, "", errors.New("SKILL.md frontmatter has unexpected indentation")
		}
		key, rawValue, ok := strings.Cut(line, ":")
		if !ok {
			return meta, "", errors.New("SKILL.md frontmatter line is not key: value")
		}
		key = strings.TrimSpace(key)
		if key == "" {
			return meta, "", errors.New("SKILL.md frontmatter key is empty")
		}
		value, next, err := frontmatterValue(front, i, strings.TrimSpace(rawValue))
		if err != nil {
			return meta, "", err
		}
		i = next
		switch key {
		case "name":
			meta.name = value
			haveName = true
		case "description":
			meta.description = strings.TrimSpace(value)
			haveDescription = true
		case "user-invocable", "user_invocable", "userInvocationOnly", "user-invocation-only", "userinvocationonly":
			parsed, err := parseYAMLBool(value)
			if err != nil {
				return meta, "", errors.New("SKILL.md user-invocable flag must be a boolean")
			}
			if key == "user-invocable" || key == "user_invocable" {
				userInvocable, haveUserInvocable = parsed, true
			} else {
				invocationOnly, haveInvocationOnly = parsed, true
			}
		default:
			// license, compatibility, metadata and unknown fields are ignored.
		}
	}
	if !haveName || meta.name == "" {
		return meta, "", errors.New("SKILL.md frontmatter is missing name")
	}
	if !haveDescription || meta.description == "" {
		return meta, "", errors.New("SKILL.md frontmatter is missing description")
	}
	if utf8.RuneCountInString(meta.description) > maxDescriptionRunes {
		return meta, "", errors.New("SKILL.md description exceeds 1024 characters")
	}
	if haveUserInvocable {
		meta.userInvocable = userInvocable
	} else if haveInvocationOnly {
		meta.userInvocable = invocationOnly
	}
	return meta, body, nil
}

func frontmatterValue(lines []string, i int, raw string) (string, int, error) {
	if raw == "|" || raw == "|-" || raw == "|+" || raw == ">" || raw == ">-" || raw == ">+" {
		folded := strings.HasPrefix(raw, ">")
		var block []string
		minIndent := -1
		j := i + 1
		for ; j < len(lines); j++ {
			line := lines[j]
			if strings.TrimSpace(line) == "" {
				block = append(block, "")
				continue
			}
			indent := leadingIndent(line)
			if indent == 0 {
				break
			}
			if minIndent < 0 || indent < minIndent {
				minIndent = indent
			}
			block = append(block, line)
		}
		if minIndent < 0 {
			return "", j - 1, nil
		}
		for k, line := range block {
			if len(line) >= minIndent {
				block[k] = line[minIndent:]
			} else {
				block[k] = strings.TrimSpace(line)
			}
		}
		// Drop trailing blank lines.
		for len(block) > 0 && strings.TrimSpace(block[len(block)-1]) == "" {
			block = block[:len(block)-1]
		}
		if folded {
			var parts []string
			for _, line := range block {
				if strings.TrimSpace(line) == "" {
					parts = append(parts, "\n")
					continue
				}
				parts = append(parts, strings.TrimSpace(line))
			}
			return strings.TrimSpace(strings.Join(parts, " ")), j - 1, nil
		}
		return strings.Join(block, "\n"), j - 1, nil
	}
	value, err := parseScalar(raw)
	if err != nil {
		return "", i, err
	}
	// Plain scalars may continue on indented lines (folded line breaks).
	j := i
	var parts []string
	if value != "" {
		parts = append(parts, value)
	}
	for j+1 < len(lines) {
		next := lines[j+1]
		if strings.TrimSpace(next) == "" || leadingIndent(next) == 0 {
			break
		}
		trimmed := strings.TrimSpace(next)
		if strings.HasPrefix(trimmed, "#") {
			j++
			continue
		}
		parts = append(parts, trimmed)
		j++
	}
	return strings.Join(parts, " "), j, nil
}

func leadingIndent(line string) int {
	n := 0
	for _, r := range line {
		if r == ' ' {
			n++
		} else if r == '\t' {
			n += 2
		} else {
			break
		}
	}
	return n
}

func parseScalar(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	switch raw[0] {
	case '"':
		if len(raw) < 2 || raw[len(raw)-1] != '"' {
			// A quoted scalar may have a trailing comment after the quote.
			if idx := closingDoubleQuote(raw); idx > 0 {
				raw = raw[:idx+1]
			} else {
				return "", errors.New("SKILL.md frontmatter has an unterminated string")
			}
		}
		unquoted, err := strconv.Unquote(raw)
		if err != nil {
			return "", errors.New("SKILL.md frontmatter has an invalid quoted string")
		}
		return unquoted, nil
	case '\'':
		end := -1
		for i := 1; i < len(raw); i++ {
			if raw[i] == '\'' {
				if i+1 < len(raw) && raw[i+1] == '\'' {
					i++
					continue
				}
				end = i
				break
			}
		}
		if end < 0 {
			return "", errors.New("SKILL.md frontmatter has an unterminated string")
		}
		return strings.ReplaceAll(raw[1:end], "''", "'"), nil
	default:
		if idx := inlineCommentIndex(raw); idx >= 0 {
			raw = strings.TrimSpace(raw[:idx])
		}
		if strings.HasPrefix(raw, "[") && strings.HasSuffix(raw, "]") {
			// Short lists are accepted as a scalar string for unknown keys;
			// known string fields receive the raw list text.
			raw = strings.TrimSpace(raw[1 : len(raw)-1])
		}
		return raw, nil
	}
}

func closingDoubleQuote(raw string) int {
	for i := 1; i < len(raw); i++ {
		if raw[i] == '\\' {
			i++
			continue
		}
		if raw[i] == '"' {
			return i
		}
	}
	return -1
}

func inlineCommentIndex(raw string) int {
	for i := 1; i < len(raw); i++ {
		if raw[i] == '#' && (raw[i-1] == ' ' || raw[i-1] == '\t') {
			return i
		}
	}
	return -1
}

func parseYAMLBool(raw string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "true", "yes", "on", "1":
		return true, nil
	case "false", "no", "off", "0":
		return false, nil
	default:
		return false, errors.New("not a boolean")
	}
}
