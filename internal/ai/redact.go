package ai

import (
	"encoding/json"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

const Redacted = "[REDACTED]"

var (
	pemSecretPattern  = regexp.MustCompile(`(?s)-----BEGIN (?:[A-Z0-9 ]*PRIVATE KEY|OPENSSH PRIVATE KEY)-----.*?-----END (?:[A-Z0-9 ]*PRIVATE KEY|OPENSSH PRIVATE KEY)-----`)
	bearerPattern     = regexp.MustCompile(`(?i)\b(Bearer\s+)[A-Za-z0-9._~+/=-]{8,}`)
	jwtPattern        = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{4,}\.[A-Za-z0-9_-]{4,}\.[A-Za-z0-9_-]{4,}\b`)
	awsKeyPattern     = regexp.MustCompile(`\b(?:AKIA|ASIA)[A-Z0-9]{16}\b`)
	headerPattern     = regexp.MustCompile(`(?im)(\b(?:authorization|proxy-authorization|cookie|set-cookie|x-api-key)\b\s*[:=]\s*)([^\r\n]+)`)
	assignmentPattern = regexp.MustCompile(`(?i)(\b(?:api[_-]?key|access[_-]?token|refresh[_-]?token|client[_-]?secret|secret(?:[_-]?key)?|private[_-]?key|token|password|passwd|credential|session(?:[_-]?(?:key|token))?|signature)\b\s*[:=]\s*)("(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'|[^\s,;&}]+)`)
)

// sensitiveField reports fields whose values must never cross the model trust
// boundary. It intentionally favours false positives over credential leaks.
func sensitiveField(key string) bool {
	normalized := strings.ToLower(strings.TrimSpace(key))
	replacer := strings.NewReplacer("_", "", "-", "", ".", "", " ", "")
	compact := replacer.Replace(normalized)
	if normalized == "auth_required" || normalized == "token_usage" || normalized == "token_usage_source" {
		return false
	}
	exact := map[string]bool{
		"auth": true, "authorization": true, "proxyauthorization": true,
		"cookie": true, "setcookie": true, "cookies": true,
		"apikey": true, "xapikey": true, "key": true, "accesskey": true, "secretkey": true,
		"accesstoken": true, "refreshtoken": true, "session": true, "sessiontoken": true,
		"idtoken": true, "token": true, "secret": true, "clientsecret": true,
		"password": true, "passwd": true, "credential": true, "credentials": true,
		"privatekey": true, "sessionkey": true, "sessionid": true, "jwt": true,
		"signature": true, "sig": true, "secretaccesskey": true,
	}
	if exact[compact] {
		return true
	}
	return strings.HasSuffix(compact, "apikey") || strings.HasSuffix(compact, "password") ||
		strings.HasSuffix(compact, "secret") || strings.HasSuffix(compact, "token") ||
		strings.HasSuffix(compact, "signature") || strings.HasSuffix(compact, "credential")
}

// RedactURL removes userinfo and masks credential-like query values while
// retaining URL structure and non-sensitive parameters for analysis.
func RedactURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return redactNonURLText(raw)
	}
	if u.User != nil {
		u.User = url.User(Redacted)
	}
	q := u.Query()
	for key, values := range q {
		if !sensitiveField(key) {
			continue
		}
		for i := range values {
			values[i] = Redacted
		}
		q[key] = values
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// RedactText masks common header, assignment, bearer, JWT, cloud-key and PEM
// forms. URLs are handled first so signed query parameters do not leak merely
// because their values use characters not covered by assignmentPattern.
func RedactText(value string) string {
	if value == "" {
		return value
	}
	value = redactURLsInText(value)
	return redactNonURLText(value)
}

func redactNonURLText(value string) string {
	value = pemSecretPattern.ReplaceAllString(value, Redacted)
	value = bearerPattern.ReplaceAllString(value, `${1}`+Redacted)
	value = jwtPattern.ReplaceAllString(value, Redacted)
	value = awsKeyPattern.ReplaceAllString(value, Redacted)
	value = headerPattern.ReplaceAllString(value, `${1}`+Redacted)
	value = assignmentPattern.ReplaceAllString(value, `${1}`+Redacted)
	return value
}

var urlInTextPattern = regexp.MustCompile(`https?://[^\s<>"']+`)

func redactURLsInText(value string) string {
	return urlInTextPattern.ReplaceAllStringFunc(value, func(raw string) string {
		// Keep common prose/code punctuation outside the URL passed to net/url.
		trimmed := strings.TrimRight(raw, "),;]}")
		suffix := raw[len(trimmed):]
		return RedactURL(trimmed) + suffix
	})
}

// RedactValue recursively removes sensitive fields and masks strings in tool
// results and asset evidence. Map keys are retained for non-sensitive values so
// normal evidence remains useful to the model.
func RedactValue(value any) any {
	switch x := value.(type) {
	case string:
		return RedactText(x)
	case map[string]any:
		out := make(map[string]any, len(x))
		for key, item := range x {
			if sensitiveField(key) {
				out[key] = Redacted
				continue
			}
			out[key] = RedactValue(item)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i := range x {
			out[i] = RedactValue(x[i])
		}
		return out
	case []string:
		out := make([]string, len(x))
		for i := range x {
			out[i] = RedactText(x[i])
		}
		return out
	default:
		return value
	}
}

// RedactJSON best-effort preserves a compact JSON tool response. Invalid JSON
// still receives the same conservative text redaction.
func RedactJSON(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return json.RawMessage(`{}`)
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		masked, _ := json.Marshal(RedactText(string(raw)))
		return masked
	}
	masked, err := json.Marshal(RedactValue(value))
	if err != nil {
		return json.RawMessage(`"{redaction_error}"`)
	}
	return masked
}

// RedactToolResult masks both structured and unstructured tool output before
// it is persisted or sent back to a model.
func RedactToolResult(result string) string {
	var value any
	if json.Unmarshal([]byte(result), &value) == nil {
		if raw, err := json.Marshal(RedactValue(value)); err == nil {
			return string(raw)
		}
	}
	return RedactText(result)
}

// RedactStrings returns sorted, unique redacted evidence references.
func RedactStrings(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = RedactText(strings.TrimSpace(value))
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}
