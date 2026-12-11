package security

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

var (
	reBearer     = regexp.MustCompile(`(?i)(Bearer\s+)[A-Za-z0-9\-._~+/]+=*`)
	rePEM        = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`)
	reURLCreds   = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.\-]*://)([^\s"'@:]*:[^\s"'@]+)@`)
	reQuotedKV   = regexp.MustCompile(`(?i)(["']?[A-Za-z0-9_.\-]*(?:api[_-]?key|apikey|access[_-]?key|secret[_-]?key|client[_-]?secret|sign[_-]?key|private[_-]?key|token|secret|password|passphrase|authorization|x-api-key|credential|(?:^|[_-])pass\b)[A-Za-z0-9_.\-]*["']?\s*[:=]\s*)(?:"([^"\n]*)"|'([^'\n]*)'|([^\s"',;}{]+))`)
	rePrefixed   = regexp.MustCompile(`\b(wg_[A-Za-z0-9_\-]{6,}|cosmo_[A-Za-z0-9_\-]{8,}|sk_[A-Za-z0-9_\-]{8,}|ghp_[A-Za-z0-9]{12,}|AKIA[0-9A-Z]{16}|eyJ[A-Za-z0-9_\-]{10,}\.[A-Za-z0-9_\-]{10,}\.[A-Za-z0-9_\-]{10,})\b`)
	reEmail      = regexp.MustCompile(`\b[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}\b`)
	reSensitiveK = regexp.MustCompile(`(?i)(api[_-]?key|apikey|access[_-]?key|secret[_-]?key|client[_-]?secret|sign[_-]?key|private[_-]?key|token|secret|password|passphrase|authorization|credential|(?:^|[_-])pass(?:\b|_))`)
)

// RejectControlChars rejects null bytes and ASCII control characters (except \t, \n, \r).
func RejectControlChars(label, value string) error {
	for i := 0; i < len(value); i++ {
		c := value[i]
		if c == 0 || (c < 0x20 && c != '\t' && c != '\n' && c != '\r') || c == 0x7f {
			return fmt.Errorf("%s contains disallowed control character at offset %d", label, i)
		}
	}
	return nil
}

// ValidateResourceID rejects control chars and query/fragment/percent characters
// that agents sometimes hallucinate into identifiers.
func ValidateResourceID(label, id string) error {
	if err := RejectControlChars(label, id); err != nil {
		return err
	}
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%s must not be empty", label)
	}
	if strings.ContainsAny(id, "?#%\\") {
		return fmt.Errorf("%s %q contains disallowed characters (?, #, %%, or \\)", label, id)
	}
	if strings.Contains(id, "..") {
		return fmt.Errorf("%s %q must not contain path traversal (..)", label, id)
	}
	return nil
}

// canonicalizeWithAncestors resolves symlinks on p (including dangling symlinks)
// and on the deepest existing ancestor of p so macOS /var -> /private/var symlink
// aliases compare equal and dangling symlinks cannot escape the workspace root.
func canonicalizeWithAncestors(p string) string {
	return canonicalizeWithDepth(p, 0)
}

func canonicalizeWithDepth(p string, depth int) string {
	p = filepath.Clean(p)
	if depth > 16 {
		return p
	}
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	// Handle dangling symlink directly at p
	if fi, err := os.Lstat(p); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		if target, rerr := os.Readlink(p); rerr == nil {
			if !filepath.IsAbs(target) {
				target = filepath.Join(filepath.Dir(p), target)
			}
			return canonicalizeWithDepth(target, depth+1)
		}
	}
	var tail []string
	cur := p
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return p
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
		if real, err := filepath.EvalSymlinks(cur); err == nil {
			parts := append([]string{real}, tail...)
			return filepath.Join(parts...)
		}
		if fi, err := os.Lstat(cur); err == nil && fi.Mode()&os.ModeSymlink != 0 {
			if target, rerr := os.Readlink(cur); rerr == nil {
				if !filepath.IsAbs(target) {
					target = filepath.Join(filepath.Dir(cur), target)
				}
				parts := append([]string{target}, tail...)
				return canonicalizeWithDepth(filepath.Join(parts...), depth+1)
			}
		}
	}
}

// SafePath resolves rel relative to cwd and ensures it does not escape cwd
// unless allowOutside is true.
func SafePath(cwd, target string, allowOutside bool) (string, error) {
	if err := RejectControlChars("path", target); err != nil {
		return "", err
	}
	if strings.TrimSpace(target) == "" {
		return "", fmt.Errorf("path must not be empty")
	}
	absCwd, err := filepath.Abs(cwd)
	if err != nil {
		return "", err
	}
	absCwd = canonicalizeWithAncestors(absCwd)

	var resolved string
	if filepath.IsAbs(target) {
		resolved = canonicalizeWithAncestors(target)
	} else {
		resolved = canonicalizeWithAncestors(filepath.Join(absCwd, target))
	}

	if !allowOutside {
		rel, err := filepath.Rel(absCwd, resolved)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", fmt.Errorf("path %q escapes workspace root %q", target, absCwd)
		}
	}
	return resolved, nil
}

// RedactSecrets scrubs PEM keys, URL credentials, bearer tokens, API keys, JWTs,
// quoted/unquoted secret assignments, and multi-word passphrases.
func RedactSecrets(input string) string {
	s := rePEM.ReplaceAllString(input, "[REDACTED_PRIVATE_KEY]")
	s = reURLCreds.ReplaceAllString(s, "${1}[REDACTED]@")
	s = reBearer.ReplaceAllString(s, "${1}[REDACTED]")
	s = reQuotedKV.ReplaceAllStringFunc(s, func(match string) string {
		subs := reQuotedKV.FindStringSubmatch(match)
		if len(subs) < 5 {
			return match
		}
		prefix := subs[1]
		// Preserve ${ENV_VAR} placeholders
		val := subs[2]
		quote := `"`
		if val == "" && subs[3] != "" {
			val = subs[3]
			quote = `'`
		} else if val == "" {
			val = subs[4]
			quote = ""
		}
		if strings.HasPrefix(strings.TrimSpace(val), "${") && strings.HasSuffix(strings.TrimSpace(val), "}") {
			return match
		}
		if quote != "" {
			return prefix + quote + "[REDACTED]" + quote
		}
		return prefix + "[REDACTED]"
	})
	s = rePrefixed.ReplaceAllString(s, "[REDACTED]")
	return s
}

func redactStructuredValue(v any, sensitiveParent bool) any {
	switch x := v.(type) {
	case map[string]any:
		// Detect header-rule / key-value pair objects such as {name: "X-Api-Key", value: "plain123"}
		// or {named: "Authorization", value: "secret"} and mark sibling value/default fields sensitive.
		siblingValueSensitive := false
		for _, nameKey := range []string{"name", "named", "key", "header"} {
			if nv, ok := x[nameKey].(string); ok && reSensitiveK.MatchString(nv) {
				siblingValueSensitive = true
				break
			}
		}
		out := make(map[string]any, len(x))
		for k, val := range x {
			lk := strings.ToLower(k)
			sens := sensitiveParent || reSensitiveK.MatchString(k) || (siblingValueSensitive && (lk == "value" || lk == "default"))
			if s, ok := val.(string); ok && sens {
				if strings.HasPrefix(strings.TrimSpace(s), "${") && strings.HasSuffix(strings.TrimSpace(s), "}") {
					out[k] = s
				} else {
					out[k] = "[REDACTED]"
				}
				continue
			}
			out[k] = redactStructuredValue(val, sens)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, elem := range x {
			out[i] = redactStructuredValue(elem, sensitiveParent)
		}
		return out
	case string:
		if sensitiveParent {
			if strings.HasPrefix(strings.TrimSpace(x), "${") && strings.HasSuffix(strings.TrimSpace(x), "}") {
				return x
			}
			return "[REDACTED]"
		}
		return RedactForBundle(x)
	default:
		return v
	}
}

// RedactStructuredFile structurally redacts JSON/YAML files by sensitive key name,
// URL credentials, PEM blocks, bearer tokens, prefixed secrets, and emails.
// Returns (redactedContent, fellBackToText) where fellBackToText is true when a
// .json/.yaml/.yml file failed structural parsing and used regex fallback.
func RedactStructuredFile(filename, input string) (string, bool) {
	ext := strings.ToLower(filepath.Ext(filename))
	if ext == ".json" {
		var parsed any
		if json.Unmarshal([]byte(input), &parsed) == nil {
			redacted := redactStructuredValue(parsed, false)
			if b, err := json.MarshalIndent(redacted, "", "  "); err == nil {
				return RedactForBundle(string(b)) + "\n", false
			}
		}
		return RedactForBundle(input), true
	}
	if ext == ".yaml" || ext == ".yml" {
		var parsed any
		if yaml.Unmarshal([]byte(input), &parsed) == nil && parsed != nil {
			redacted := redactStructuredValue(parsed, false)
			if b, err := yaml.Marshal(redacted); err == nil {
				return RedactForBundle(string(b)), false
			}
		}
		return RedactForBundle(input), true
	}
	return RedactForBundle(input), false
}

// RedactForBundle scrubs secrets plus emails for safe external support sharing.
func RedactForBundle(input string) string {
	s := RedactSecrets(input)
	s = reEmail.ReplaceAllString(s, "[REDACTED_EMAIL]")
	return s
}
