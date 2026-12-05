package rules

// DictionaryService owns the fixed dictionaries' PostgreSQL entries: boot
// seeding, entry-level append/delete, import, reset-to-seeds and the scanner
// read path. The scanner consumes database rows only — there is no built-in
// default + file-override model anymore.

import (
	"bytes"
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/xyuxu/xlens/internal/service/contract"
	"github.com/xyuxu/xlens/internal/storage"
)

const (
	// MaxDictionaryBytes caps one import/upload body (multipart TXT).
	MaxDictionaryBytes = 4 << 20
	// MaxDictionaryLines caps the total stored entries per dictionary.
	MaxDictionaryLines = 100000
	// MaxDictionaryLineBytes caps one entry.
	MaxDictionaryLineBytes = 4096
)

// DictionaryEntry is one stored line (API paging shape).
type DictionaryEntry struct {
	ID    int64  `json:"id"`
	Kind  string `json:"kind,omitempty"`
	Value string `json:"value"`
}

// DictionaryCard is the console list shape (one fixed dictionary).
type DictionaryCard struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Family      string `json:"family"`
	Kind        string `json:"kind"`
	// Entries is the total for wordlists. For the credential family the two
	// halves are reported separately (Entries = Usernames + Passwords).
	Entries   int `json:"entries"`
	Usernames int `json:"usernames,omitempty"`
	Passwords int `json:"passwords,omitempty"`
	// Modified marks operator content: seeded boot never replays over it and
	// Reset is the explicit way back to the seed files.
	Modified bool `json:"modified"`
}

// DictionaryPage is the paged entries read.
type DictionaryPage struct {
	Items    []*DictionaryEntry `json:"items"`
	Total    int                `json:"total"`
	Offset   int                `json:"offset"`
	Limit    int                `json:"limit"`
	Modified bool               `json:"modified"`
}

// DictionaryService persists and serves the fixed dictionary catalog. The
// zero catalog is fixed by the product; the service only manages entries.
type DictionaryService struct {
	repo *storage.DictionaryRepo

	mu    sync.Mutex
	cache map[string][]string // "name\x00kind" → scanner read path
}

// NewDictionaryService builds the service over the PostgreSQL dictionary repo.
func NewDictionaryService(repo *storage.DictionaryRepo) *DictionaryService {
	return &DictionaryService{repo: repo, cache: map[string][]string{}}
}

// ---------------------------------------------------------------------------
// Seeding
// ---------------------------------------------------------------------------

// Seed primes a fresh deployment: for every catalog definition without a
// dictionary_state row the rule-data seeds are parsed and inserted, and the
// state row is written with modified=false. A dictionary that already has a
// state row is NEVER replayed — operator content (including a deliberate
// "delete everything") wins. A missing rule bundle writes no state row, so
// the next boot after the bundle is installed still seeds.
func (s *DictionaryService) Seed(ctx context.Context) (map[string]int, error) {
	counts := map[string]int{}
	var errs []error
	for _, def := range dictionaryCatalog {
		has, err := s.repo.HasDictionaryState(ctx, def.Name)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if has {
			continue // operator content or an earlier seed: never replay
		}
		seeds, err := s.seedValues(def)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		added := 0
		ok := true
		for kind, values := range seeds {
			if len(values) == 0 {
				continue
			}
			n, _, err := s.repo.AppendDictionaryEntries(ctx, def.Name, kind, values)
			if err != nil {
				errs = append(errs, err)
				ok = false
				break
			}
			added += n
		}
		if !ok || added == 0 {
			continue // partial failure or empty seeds: no state row, retry next boot
		}
		if err := s.repo.SetDictionaryState(ctx, def.Name, false); err != nil {
			errs = append(errs, err)
			continue
		}
		s.invalidate(def.Name)
		counts[def.Name] = added
	}
	return counts, errors.Join(errs...)
}

// seedValues parses the def's seed assets into per-kind value lists (merged
// and deduplicated in seed order). A missing rules bundle yields empty lists.
func (s *DictionaryService) seedValues(def DictionaryDef) (map[string][]string, error) {
	out := map[string][]string{}
	if seedAssets == nil {
		return out, nil
	}
	read := func(paths []string) ([]string, error) {
		var lines []string
		for _, path := range paths {
			data, err := seedAssets.ReadFile(path)
			if err != nil {
				return nil, err
			}
			if data == nil {
				continue // missing asset: degrade to empty (loader already logged)
			}
			lines = append(lines, DictionaryLines(data)...)
		}
		return normalizeDictionaryValues(lines), nil
	}
	var err error
	if out[def.Kind], err = read(def.EntrySeeds); err != nil {
		return nil, err
	}
	if out[DictionaryKindUsername], err = read(def.UsernameSeeds); err != nil {
		return nil, err
	}
	if out[DictionaryKindPassword], err = read(def.PasswordSeeds); err != nil {
		return nil, err
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Console reads
// ---------------------------------------------------------------------------

// List returns the console card data for the fixed catalog.
func (s *DictionaryService) List(ctx context.Context) ([]*DictionaryCard, error) {
	out := make([]*DictionaryCard, 0, len(dictionaryCatalog))
	for _, def := range dictionaryCatalog {
		card := &DictionaryCard{
			Name:        def.Name,
			Title:       def.Title,
			Description: def.Description,
			Family:      def.Family,
			Kind:        def.Kind,
		}
		switch def.Family {
		case DictionaryFamilyCredential:
			usernames, passwords, err := s.repo.CountDictionaryCredentials(ctx, def.Name)
			if err != nil {
				return nil, err
			}
			card.Usernames, card.Passwords = usernames, passwords
			card.Entries = usernames + passwords
		default:
			n, err := s.repo.CountDictionaryEntries(ctx, def.Name)
			if err != nil {
				return nil, err
			}
			card.Entries = n
		}
		state, err := s.repo.DictionaryState(ctx, def.Name)
		if err != nil {
			return nil, err
		}
		card.Modified = state.Modified
		out = append(out, card)
	}
	return out, nil
}

// Entries pages one dictionary's entries (name+kind+value search, offset/limit).
func (s *DictionaryService) Entries(ctx context.Context, name, kind, search string, offset, limit int) (*DictionaryPage, error) {
	def, ok := DictionaryDefByName(name)
	if !ok {
		return nil, contract.Invalid("unknown dictionary: " + name)
	}
	kind, ok = resolveDictionaryKind(def, kind)
	if !ok {
		return nil, contract.Invalid("kind must be username or password for the credential dictionary")
	}
	rows, total, err := s.repo.ListDictionaryEntries(ctx, def.Name, kind, search, offset, limit)
	if err != nil {
		return nil, err
	}
	items := make([]*DictionaryEntry, 0, len(rows))
	for _, row := range rows {
		items = append(items, &DictionaryEntry{ID: row.ID, Kind: row.Kind, Value: row.Value})
	}
	state, err := s.repo.DictionaryState(ctx, def.Name)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 100
	}
	return &DictionaryPage{
		Items: items, Total: total, Offset: offset, Limit: limit, Modified: state.Modified,
	}, nil
}

// ---------------------------------------------------------------------------
// Writes
// ---------------------------------------------------------------------------

// Append adds entries (deduplicated against stored rows and inside the
// batch), enforcing the per-dictionary line cap and per-entry limits, then
// marks the dictionary modified and drops the scanner cache.
func (s *DictionaryService) Append(ctx context.Context, name, kind string, values []string) (added, skipped int, err error) {
	def, ok := DictionaryDefByName(name)
	if !ok {
		return 0, 0, contract.Invalid("unknown dictionary: " + name)
	}
	kind, ok = resolveDictionaryKind(def, kind)
	if !ok {
		return 0, 0, contract.Invalid("kind must be username or password for the credential dictionary")
	}
	values = normalizeDictionaryValues(values)
	if err := validateDictionaryValues(values); err != nil {
		return 0, 0, err
	}
	if len(values) == 0 {
		return 0, 0, nil
	}
	if err := s.checkCapacity(ctx, def, kind, len(values)); err != nil {
		return 0, 0, err
	}
	added, skipped, err = s.repo.AppendDictionaryEntries(ctx, def.Name, kind, values)
	if err != nil {
		return 0, 0, err
	}
	if err := s.repo.SetDictionaryState(ctx, def.Name, true); err != nil {
		return added, skipped, err
	}
	s.invalidate(def.Name)
	return added, skipped, nil
}

// checkCapacity enforces MaxDictionaryLines per dictionary (both credential
// halves share the dictionary budget).
func (s *DictionaryService) checkCapacity(ctx context.Context, def DictionaryDef, kind string, incoming int) error {
	if incoming >= MaxDictionaryLines {
		return contract.Invalid("dictionary exceeds the 100000-entry limit")
	}
	var current int
	var err error
	if def.Family == DictionaryFamilyCredential {
		var usernames, passwords int
		usernames, passwords, err = s.repo.CountDictionaryCredentials(ctx, def.Name)
		current = usernames + passwords
	} else {
		current, err = s.repo.CountDictionaryEntries(ctx, def.Name)
	}
	if err != nil {
		return err
	}
	if current+incoming > MaxDictionaryLines {
		return contract.Invalid("dictionary exceeds the 100000-entry limit")
	}
	return nil
}

// Delete removes entries by id (name-scoped in the repo) and marks the
// dictionary modified.
func (s *DictionaryService) Delete(ctx context.Context, name string, ids []int64) (int, error) {
	def, ok := DictionaryDefByName(name)
	if !ok {
		return 0, contract.Invalid("unknown dictionary: " + name)
	}
	if len(ids) == 0 {
		return 0, nil
	}
	deleted, err := s.repo.DeleteDictionaryEntries(ctx, def.Name, ids)
	if err != nil {
		return 0, err
	}
	if deleted > 0 {
		if err := s.repo.SetDictionaryState(ctx, def.Name, true); err != nil {
			return deleted, err
		}
		s.invalidate(def.Name)
	}
	return deleted, nil
}

// ImportAppend parses an uploaded TXT (one entry per line) and appends it —
// the upload semantics are additive, never a full replacement.
func (s *DictionaryService) ImportAppend(ctx context.Context, name, kind string, data []byte) (added, skipped int, err error) {
	if len(data) > MaxDictionaryBytes {
		return 0, 0, contract.Invalid("dictionary exceeds the 4MB limit")
	}
	if !utf8.Valid(data) {
		return 0, 0, contract.Invalid("dictionary must be valid UTF-8")
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return 0, 0, contract.Invalid("dictionary must not contain NUL bytes")
	}
	return s.Append(ctx, name, kind, DictionaryLines(data))
}

// Reset deletes the dictionary's whole content (both credential halves) and
// replays the rule-data seeds explicitly. Modified returns to false.
func (s *DictionaryService) Reset(ctx context.Context, name string) (int, error) {
	def, ok := DictionaryDefByName(name)
	if !ok {
		return 0, contract.Invalid("unknown dictionary: " + name)
	}
	if _, err := s.repo.DeleteDictionary(ctx, def.Name); err != nil {
		return 0, err
	}
	s.invalidate(def.Name)
	seeds, err := s.seedValues(def)
	if err != nil {
		return 0, err
	}
	for kind, values := range seeds {
		if len(values) == 0 {
			continue
		}
		if _, _, err := s.repo.AppendDictionaryEntries(ctx, def.Name, kind, values); err != nil {
			return 0, err
		}
	}
	if err := s.repo.SetDictionaryState(ctx, def.Name, false); err != nil {
		return 0, err
	}
	s.invalidate(def.Name)
	return s.repo.CountDictionaryEntries(ctx, def.Name)
}

// ---------------------------------------------------------------------------
// Scanner read path (capability adapters)
// ---------------------------------------------------------------------------

// Words returns the wordlist of an entry-family dictionary (subdomain brute /
// web directory fuzz). A copy is returned each call; the in-process cache is
// invalidated by every write.
func (s *DictionaryService) Words(ctx context.Context, name string) ([]string, error) {
	def, ok := DictionaryDefByName(name)
	if !ok {
		return nil, contract.Invalid("unknown dictionary: " + name)
	}
	if def.Family != DictionaryFamilyEntry {
		return nil, contract.Invalid("dictionary is not a wordlist: " + name)
	}
	return s.cachedValues(ctx, def.Name, def.Kind)
}

// Credentials returns the username/password halves of the credential family.
func (s *DictionaryService) Credentials(ctx context.Context, name string) (usernames, passwords []string, err error) {
	def, ok := DictionaryDefByName(name)
	if !ok {
		return nil, nil, contract.Invalid("unknown dictionary: " + name)
	}
	if def.Family != DictionaryFamilyCredential {
		return nil, nil, contract.Invalid("dictionary is not a credential list: " + name)
	}
	if usernames, err = s.cachedValues(ctx, def.Name, DictionaryKindUsername); err != nil {
		return nil, nil, err
	}
	if passwords, err = s.cachedValues(ctx, def.Name, DictionaryKindPassword); err != nil {
		return nil, nil, err
	}
	return usernames, passwords, nil
}

// Export resolves the export file's lines for one dictionary: wordlists
// export their only kind; the credential family exports the requested half
// (kind must be username|password).
func (s *DictionaryService) Export(ctx context.Context, name, kind string) ([]string, error) {
	def, ok := DictionaryDefByName(name)
	if !ok {
		return nil, contract.Invalid("unknown dictionary: " + name)
	}
	storedKind, ok := resolveDictionaryKind(def, kind)
	if !ok {
		return nil, contract.Invalid("kind must be username or password for the credential dictionary")
	}
	return s.cachedValues(ctx, def.Name, storedKind)
}

func (s *DictionaryService) cachedValues(ctx context.Context, name, kind string) ([]string, error) {
	key := name + "\x00" + kind
	s.mu.Lock()
	cached, ok := s.cache[key]
	s.mu.Unlock()
	if ok {
		return append([]string(nil), cached...), nil
	}
	values, err := s.repo.DictionaryValues(ctx, name, kind)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.cache[key] = values
	s.mu.Unlock()
	return append([]string(nil), values...), nil
}

// invalidate drops every cached kind of one dictionary. Writes are rare and
// the cache is small; a naive prefix sweep keeps the invalidation exact.
func (s *DictionaryService) invalidate(name string) {
	prefix := name + "\x00"
	s.mu.Lock()
	for key := range s.cache {
		if strings.HasPrefix(key, prefix) {
			delete(s.cache, key)
		}
	}
	s.mu.Unlock()
}

// ---------------------------------------------------------------------------
// Value helpers (shared with the import path)
// ---------------------------------------------------------------------------

// DictionaryLines splits dictionary content into display/parsing lines. CRLF
// is accepted; the final newline does not create an artificial empty entry.
// Import still goes through normalizeDictionaryValues before storage.
func DictionaryLines(data []byte) []string {
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	return lines
}

// normalizeDictionaryValues trims surrounding whitespace, drops blank lines
// and comments, and deduplicates preserving first-seen order.
func normalizeDictionaryValues(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" || strings.HasPrefix(v, "#") {
			continue
		}
		if _, dup := seen[v]; dup {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

// validateDictionaryValues rejects entries line-based scanners cannot consume
// predictably (oversized lines, invalid UTF-8, NUL bytes).
func validateDictionaryValues(values []string) error {
	for i, v := range values {
		if len(v) > MaxDictionaryLineBytes {
			return contract.Invalid("dictionary line " + strconv.Itoa(i+1) + " exceeds the 4096-byte limit")
		}
		if !utf8.ValidString(v) {
			return contract.Invalid("dictionary line " + strconv.Itoa(i+1) + " must be valid UTF-8")
		}
		if strings.IndexByte(v, 0) >= 0 {
			return contract.Invalid("dictionary line " + strconv.Itoa(i+1) + " must not contain NUL bytes")
		}
	}
	return nil
}
