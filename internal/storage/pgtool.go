package storage

import (
	"fmt"
	"net/url"
	"os"
	"strings"
)

// pgToolCommand is the sanitized connection material for libpq tools
// (pg_dump/pg_restore). Passwords are never placed in argv: they travel via
// PGPASSWORD, and Secret is used to redact tool stderr before it is returned.
type pgToolCommand struct {
	DSN    string
	Env    []string
	Secret string
}

// pgToolCommandFor parses both PostgreSQL URI and keyword/value DSNs, removes
// the password from the connection string, and moves search_path into libpq's
// -c options (pgx accepts it as a runtime query parameter; libpq tools do not).
func pgToolCommandFor(dsn string) (pgToolCommand, error) {
	if err := validatePostgresDSN(dsn); err != nil {
		return pgToolCommand{}, err
	}
	if strings.Contains(dsn, "://") {
		return uriPgToolCommand(dsn)
	}
	return keywordPgToolCommand(dsn)
}

func uriPgToolCommand(dsn string) (pgToolCommand, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		return pgToolCommand{}, fmt.Errorf("parse PostgreSQL URI: %w", err)
	}
	username := ""
	password := ""
	if u.User != nil {
		username = u.User.Username()
		if p, ok := u.User.Password(); ok {
			password = p
		}
	}
	q := u.Query()
	if password == "" {
		password = q.Get("password")
	}
	q.Del("password")
	moveSearchPathToOptions(q)
	if username == "" {
		u.User = nil
	} else {
		u.User = url.User(username)
	}
	// url.Values.Encode uses '+' for spaces; libpq does not percent-decode
	// '+' inside URI query values, so emit %20 instead.
	u.RawQuery = strings.ReplaceAll(q.Encode(), "+", "%20")
	return pgToolCommand{DSN: u.String(), Env: envWithPassword(password), Secret: password}, nil
}

func moveSearchPathToOptions(q url.Values) {
	searchPath := q.Get("search_path")
	if searchPath == "" {
		return
	}
	q.Del("search_path")
	option := "-c search_path=" + searchPath
	if existing := q.Get("options"); existing != "" {
		option = existing + " " + option
	}
	q.Set("options", option)
}

type keywordPair struct {
	key   string
	value string
}

func keywordPgToolCommand(dsn string) (pgToolCommand, error) {
	pairs, err := parseKeywordDSN(dsn)
	if err != nil {
		return pgToolCommand{}, err
	}
	password := ""
	filtered := make([]keywordPair, 0, len(pairs))
	for _, pair := range pairs {
		if pair.key == "password" {
			password = pair.value
			continue
		}
		filtered = append(filtered, pair)
	}
	searchPath := ""
	cleaned := make([]keywordPair, 0, len(filtered)+1)
	for _, pair := range filtered {
		if pair.key == "search_path" {
			searchPath = pair.value
			continue
		}
		cleaned = append(cleaned, pair)
	}
	if searchPath != "" {
		option := "-c search_path=" + searchPath
		found := false
		for i := range cleaned {
			if cleaned[i].key == "options" {
				if cleaned[i].value == "" {
					cleaned[i].value = option
				} else {
					cleaned[i].value += " " + option
				}
				found = true
				break
			}
		}
		if !found {
			cleaned = append(cleaned, keywordPair{key: "options", value: option})
		}
	}
	parts := make([]string, len(cleaned))
	for i, pair := range cleaned {
		parts[i] = pair.key + "=" + quoteKeywordValue(pair.value)
	}
	return pgToolCommand{DSN: strings.Join(parts, " "), Env: envWithPassword(password), Secret: password}, nil
}

func parseKeywordDSN(dsn string) ([]keywordPair, error) {
	var out []keywordPair
	for i := 0; i < len(dsn); {
		for i < len(dsn) && isDSNSpace(dsn[i]) {
			i++
		}
		if i >= len(dsn) {
			break
		}
		start := i
		for i < len(dsn) && dsn[i] != '=' && !isDSNSpace(dsn[i]) {
			i++
		}
		if i >= len(dsn) || dsn[i] != '=' {
			return nil, fmt.Errorf("invalid keyword/value DSN near %q", dsn[start:minInt(i+1, len(dsn))])
		}
		key := dsn[start:i]
		i++
		for i < len(dsn) && isDSNSpace(dsn[i]) {
			i++
		}
		var value strings.Builder
		if i < len(dsn) && dsn[i] == '\'' {
			i++
			closed := false
			for i < len(dsn) {
				switch {
				case dsn[i] == '\\' && i+1 < len(dsn):
					value.WriteByte(dsn[i+1])
					i += 2
				case dsn[i] == '\'':
					i++
					closed = true
				default:
					value.WriteByte(dsn[i])
					i++
				}
				if closed {
					break
				}
			}
			if !closed {
				return nil, fmt.Errorf("unterminated quoted value for %s", key)
			}
		} else {
			for i < len(dsn) && !isDSNSpace(dsn[i]) {
				if dsn[i] == '\\' && i+1 < len(dsn) {
					value.WriteByte(dsn[i+1])
					i += 2
					continue
				}
				value.WriteByte(dsn[i])
				i++
			}
		}
		out = append(out, keywordPair{key: key, value: value.String()})
	}
	return out, nil
}

func quoteKeywordValue(v string) string {
	if v == "" {
		return "''"
	}
	if !strings.ContainsAny(v, " \t\r\n'\\") {
		return v
	}
	v = strings.ReplaceAll(v, `\`, `\\`)
	v = strings.ReplaceAll(v, `'`, `\'`)
	return "'" + v + "'"
}

func isDSNSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n'
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// envWithPassword returns the current environment with any ambient
// PGPASSWORD removed and, when the DSN carried one, replaced by the DSN's
// password. This keeps credentials out of argv without writing a password
// file.
func envWithPassword(password string) []string {
	env := os.Environ()
	if password == "" {
		return env
	}
	out := make([]string, 0, len(env)+1)
	for _, entry := range env {
		if strings.HasPrefix(entry, "PGPASSWORD=") {
			continue
		}
		out = append(out, entry)
	}
	return append(out, "PGPASSWORD="+password)
}
