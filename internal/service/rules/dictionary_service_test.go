package rules

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/service/contract"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// newDictionaryService returns a service over a fresh isolated PostgreSQL
// schema (repository-root .xlens-test-dsn gated, like the storage tests).
func newDictionaryService(t *testing.T) *DictionaryService {
	t.Helper()
	store := storagetest.Open(t)
	return NewDictionaryService(store.DictionaryRepo)
}

func TestDictionaryLinesParsing(t *testing.T) {
	lines := DictionaryLines([]byte("admin\r\napi\r\ninternal\r\n"))
	require.Equal(t, []string{"admin", "api", "internal"}, lines)
	lines = DictionaryLines([]byte("one\n\n# note\n"))
	require.Equal(t, []string{"one", "", "# note"}, lines)
}

func TestNormalizeDictionaryValues(t *testing.T) {
	values := normalizeDictionaryValues([]string{" admin ", "", "  ", "# c", "admin", "api", "ADMIN "})
	require.Equal(t, []string{"admin", "api", "ADMIN"}, values)
}

func TestDictionaryServiceSeedsFreshStoreOnce(t *testing.T) {
	svc := newDictionaryService(t)
	ctx := context.Background()

	counts, err := svc.Seed(ctx)
	require.NoError(t, err)
	require.Len(t, counts, 3, "every fixed dictionary is primed on a fresh store")
	require.Positive(t, counts["subdomain-brute"])
	require.Positive(t, counts["web-dir"])
	require.Positive(t, counts["weak-password"])

	cards, err := svc.List(ctx)
	require.NoError(t, err)
	require.Len(t, cards, 3)
	byName := map[string]*DictionaryCard{}
	for _, card := range cards {
		byName[card.Name] = card
		require.False(t, card.Modified, card.Name)
	}
	require.Equal(t, "子域名爆破字典", byName["subdomain-brute"].Title)
	require.Equal(t, "entry", byName["subdomain-brute"].Kind)
	require.Equal(t, "credential", byName["weak-password"].Family)
	require.Positive(t, byName["weak-password"].Usernames)
	require.Positive(t, byName["weak-password"].Passwords)
	require.Equal(t, byName["weak-password"].Usernames+byName["weak-password"].Passwords,
		byName["weak-password"].Entries)

	// A second boot never replays: state rows exist, counts unchanged.
	counts2, err := svc.Seed(ctx)
	require.NoError(t, err)
	require.Empty(t, counts2)
	cards2, err := svc.List(ctx)
	require.NoError(t, err)
	for _, card := range cards2 {
		require.Equal(t, byName[card.Name].Entries, card.Entries, card.Name)
	}

	// The scanner read path returns the seeded rows.
	words, err := svc.Words(ctx, "subdomain-brute")
	require.NoError(t, err)
	require.Greater(t, len(words), 10000)
	usernames, passwords, err := svc.Credentials(ctx, "weak-password")
	require.NoError(t, err)
	require.Equal(t, byName["weak-password"].Usernames, len(usernames))
	require.Equal(t, byName["weak-password"].Passwords, len(passwords))
}

func TestDictionaryServiceAppendMarksModifiedAndInvalidatesCache(t *testing.T) {
	svc := newDictionaryService(t)
	ctx := context.Background()
	_, err := svc.Seed(ctx)
	require.NoError(t, err)

	words, err := svc.Words(ctx, "web-dir")
	require.NoError(t, err)
	base := len(words)

	added, skipped, err := svc.Append(ctx, "web-dir", "", []string{"zz-custom-path", "admin.php"})
	require.NoError(t, err)
	// "admin.php" may already exist in the seeded list; the unique new value
	// must be added and the rest reported as skipped.
	require.Equal(t, 1, added)
	require.Equal(t, 1, skipped)

	// modified=true (operator content) and the scanner cache is invalidated.
	state, err := svc.repo.DictionaryState(ctx, "web-dir")
	require.NoError(t, err)
	require.True(t, state.Modified)
	words, err = svc.Words(ctx, "web-dir")
	require.NoError(t, err)
	require.Len(t, words, base+1)
	require.Equal(t, "zz-custom-path", words[len(words)-1])

	// Blank lines and comments collapse to nothing; an empty batch is a no-op.
	added, skipped, err = svc.Append(ctx, "web-dir", "entry", []string{"", "  ", "# note"})
	require.NoError(t, err)
	require.Equal(t, 0, added)
	require.Equal(t, 0, skipped)
}

func TestDictionaryServiceDeleteAndReset(t *testing.T) {
	svc := newDictionaryService(t)
	ctx := context.Background()
	_, err := svc.Seed(ctx)
	require.NoError(t, err)

	page, err := svc.Entries(ctx, "subdomain-brute", "", "", 0, 5)
	require.NoError(t, err)
	require.Len(t, page.Items, 5)
	require.False(t, page.Modified)

	// Entry-level delete: two ids, one for each dictionary half check.
	ids := []int64{page.Items[0].ID, page.Items[1].ID}
	deleted, err := svc.Delete(ctx, "subdomain-brute", ids)
	require.NoError(t, err)
	require.Equal(t, 2, deleted)
	page, err = svc.Entries(ctx, "subdomain-brute", "", "", 0, 5)
	require.NoError(t, err)
	require.True(t, page.Modified)
	// Cached read path reflects the deletion.
	words, err := svc.Words(ctx, "subdomain-brute")
	require.NoError(t, err)
	require.Len(t, words, page.Total)

	// Reset replays the seeds explicitly and clears modified.
	entries, err := svc.Reset(ctx, "subdomain-brute")
	require.NoError(t, err)
	require.Equal(t, len(words)+2, entries)
	state, err := svc.repo.DictionaryState(ctx, "subdomain-brute")
	require.NoError(t, err)
	require.False(t, state.Modified)
	page, err = svc.Entries(ctx, "subdomain-brute", "", "", 0, 3)
	require.NoError(t, err)
	require.False(t, page.Modified)
	require.Len(t, page.Items, 3)

	// Reset on the credential dictionary rebuilds both halves.
	usernames, passwords, err := svc.Credentials(ctx, "weak-password")
	require.NoError(t, err)
	nUser, nPass := len(usernames), len(passwords)
	entries, err = svc.Reset(ctx, "weak-password")
	require.NoError(t, err)
	require.Equal(t, nUser+nPass, entries)
	usernames, passwords, err = svc.Credentials(ctx, "weak-password")
	require.NoError(t, err)
	require.Len(t, usernames, nUser)
	require.Len(t, passwords, nPass)
}

func TestDictionaryServiceAppendValidation(t *testing.T) {
	svc := newDictionaryService(t)
	ctx := context.Background()

	// Unknown dictionary.
	_, _, err := svc.Append(ctx, "nope", "", []string{"x"})
	require.True(t, contract.IsValidation(err), err)

	// Credential dictionary requires an explicit half.
	_, _, err = svc.Append(ctx, "weak-password", "", []string{"x"})
	require.True(t, contract.IsValidation(err), err)
	_, _, err = svc.Append(ctx, "weak-password", "entry", []string{"x"})
	require.True(t, contract.IsValidation(err), err)

	// Oversized line.
	_, _, err = svc.Append(ctx, "web-dir", "", []string{strings.Repeat("a", MaxDictionaryLineBytes+1)})
	require.True(t, contract.IsValidation(err), err)

	// NUL byte.
	_, _, err = svc.Append(ctx, "web-dir", "", []string{"bad\x00line"})
	require.True(t, contract.IsValidation(err), err)

	// Words on a credential dictionary and unknown names are rejected.
	_, err = svc.Words(ctx, "weak-password")
	require.Error(t, err)
	_, err = svc.Words(ctx, "nope")
	require.Error(t, err)
	_, _, err = svc.Credentials(ctx, "web-dir")
	require.Error(t, err)
}

func TestDictionaryServiceImportAppend(t *testing.T) {
	svc := newDictionaryService(t)
	ctx := context.Background()
	_, err := svc.Seed(ctx)
	require.NoError(t, err)

	added, skipped, err := svc.ImportAppend(ctx, "weak-password", "username",
		[]byte("imported-user\r\nimported-user\n# comment\n\nroot\n"))
	require.NoError(t, err)
	require.Equal(t, 1, added)
	require.Equal(t, 1, skipped, "root already exists")
	page, err := svc.Entries(ctx, "weak-password", "username", "imported-user", 0, 10)
	require.NoError(t, err)
	require.Equal(t, 1, page.Total)
	require.Equal(t, "username", page.Items[0].Kind)

	// Oversized import body.
	_, _, err = svc.ImportAppend(ctx, "web-dir", "", []byte(strings.Repeat("a\n", 3)+strings.Repeat("b", MaxDictionaryBytes)))
	require.True(t, contract.IsValidation(err), err)

	// Invalid UTF-8 and NUL bytes.
	_, _, err = svc.ImportAppend(ctx, "web-dir", "", []byte{0xff, 0xfe})
	require.True(t, contract.IsValidation(err), err)
	_, _, err = svc.ImportAppend(ctx, "web-dir", "", []byte("good\x00bad"))
	require.True(t, contract.IsValidation(err), err)
}
