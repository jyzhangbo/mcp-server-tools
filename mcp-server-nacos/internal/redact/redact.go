package redact

import (
	"regexp"
	"strings"
)

const maskValue = "******"

var (
	// Matches sensitive key names in YAML/properties/JSON (case-insensitive).
	sensitiveKeyRe = regexp.MustCompile(`(?i)(password|passwd|pwd|secret|token|api[-_]?key|access[-_]?key|secret[-_]?key|private[-_]?key|app[-_]?secret|client[-_]?secret|authorization|credential)`)

	// JSON: "key": "value"
	jsonKVRe = regexp.MustCompile(`("([^"\\]+)"\s*:\s*")([^"\\]*(?:\\.[^"\\]*)*)(")`)

	// YAML/Properties line: optional indent, key, separator (: or =), value
	lineKVRe = regexp.MustCompile(`^(\s*[^#;=\s:][^=:\n]*?)(\s*[:=]\s*)(.+?)\s*$`)

	// Embedded credentials in URLs: scheme://user:pass@host or scheme://:pass@host
	urlCredRe = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://[^/\s:@]*:)([^@\s]+)@`)
)

// MaskContent redacts sensitive configuration values across YAML, properties, JSON, and URLs.
func MaskContent(content string) string {
	if content == "" {
		return content
	}

	// First mask JSON string values for sensitive keys.
	masked := jsonKVRe.ReplaceAllStringFunc(content, func(match string) string {
		parts := jsonKVRe.FindStringSubmatch(match)
		if len(parts) < 5 {
			return match
		}
		key := parts[2]
		val := parts[3]
		if val == "" || !sensitiveKeyRe.MatchString(key) {
			return match
		}
		return parts[1] + maskValue + parts[4]
	})

	lines := strings.Split(masked, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, ";") {
			continue
		}
		// Mask credentials inside URLs (e.g. redis://:pwd@host, amqp://user:pwd@host)
		line = urlCredRe.ReplaceAllString(line, "${1}"+maskValue+"@")

		// Skip JSON-like lines already handled above
		if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, `"`) {
			lines[i] = line
			continue
		}

		if m := lineKVRe.FindStringSubmatch(line); len(m) == 4 {
			key := strings.Trim(strings.TrimSpace(m[1]), `"'`)
			sep := m[2]
			val := m[3]
			// Preserve empty or block-start values (e.g., YAML map header `secret:`)
			if val != "" && val != "|" && val != ">" && sensitiveKeyRe.MatchString(key) {
				// Keep inline comment if present
				comment := ""
				if idx := strings.Index(val, " #"); idx >= 0 {
					comment = val[idx:]
					val = strings.TrimSpace(val[:idx])
				}
				if strings.HasPrefix(val, `"`) && strings.HasSuffix(val, `"`) {
					line = m[1] + sep + `"` + maskValue + `"` + comment
				} else if strings.HasPrefix(val, `'`) && strings.HasSuffix(val, `'`) {
					line = m[1] + sep + `'` + maskValue + `'` + comment
				} else {
					line = m[1] + sep + maskValue + comment
				}
			}
		}
		lines[i] = line
	}
	return strings.Join(lines, "\n")
}
