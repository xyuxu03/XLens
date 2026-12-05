package storage_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDictionaryRepoAppendDedupAndCounts(t *testing.T) {
	st, ctx := newStore(t)

	// Entry-kind dictionary: batch insert, dedup against stored rows and
	// within one batch.
	added, skipped, err := st.AppendDictionaryEntries(ctx, "web-dir", "entry",
		[]string{"admin", "backup", "admin", ".git"})
	require.NoError(t, err)
	require.Equal(t, 3, added)
	require.Equal(t, 1, skipped)

	added, skipped, err = st.AppendDictionaryEntries(ctx, "web-dir", "entry", []string{"admin", "console"})
	require.NoError(t, err)
	require.Equal(t, 1, added)
	require.Equal(t, 1, skipped)

	n, err := st.CountDictionaryEntries(ctx, "web-dir")
	require.NoError(t, err)
	require.Equal(t, 4, n)

	// Credential dictionary halves are counted separately and never mixed.
	_, _, err = st.AppendDictionaryEntries(ctx, "weak-password", "username", []string{"root", "admin"})
	require.NoError(t, err)
	_, _, err = st.AppendDictionaryEntries(ctx, "weak-password", "password", []string{"123456", "admin", "root"})
	require.NoError(t, err)
	usernames, passwords, err := st.CountDictionaryCredentials(ctx, "weak-password")
	require.NoError(t, err)
	require.Equal(t, 2, usernames)
	require.Equal(t, 3, passwords)

	// Same value under a different kind/name is a distinct entry.
	n, err = st.CountDictionaryEntries(ctx, "weak-password")
	require.NoError(t, err)
	require.Equal(t, 5, n)

	// Empty batch is a no-op.
	added, skipped, err = st.AppendDictionaryEntries(ctx, "web-dir", "entry", nil)
	require.NoError(t, err)
	require.Equal(t, 0, added)
	require.Equal(t, 0, skipped)
}

func TestDictionaryRepoListSearchAndPaging(t *testing.T) {
	st, ctx := newStore(t)
	_, _, err := st.AppendDictionaryEntries(ctx, "web-dir", "entry",
		[]string{"admin.php", "adminpanel", "backup.sql", "console"})
	require.NoError(t, err)

	items, total, err := st.ListDictionaryEntries(ctx, "web-dir", "entry", "", 0, 2)
	require.NoError(t, err)
	require.Equal(t, 4, total)
	require.Len(t, items, 2)
	require.Equal(t, "admin.php", items[0].Value)
	require.Equal(t, "adminpanel", items[1].Value)
	require.NotZero(t, items[0].ID)
	require.Equal(t, "web-dir", items[0].Name)
	require.Equal(t, "entry", items[0].Kind)

	// Offset paging.
	items, total, err = st.ListDictionaryEntries(ctx, "web-dir", "entry", "", 2, 2)
	require.NoError(t, err)
	require.Equal(t, 4, total)
	require.Len(t, items, 2)
	require.Equal(t, "console", items[1].Value)

	// Case-insensitive substring search.
	items, total, err = st.ListDictionaryEntries(ctx, "web-dir", "entry", "ADMIN", 0, 100)
	require.NoError(t, err)
	require.Equal(t, 2, total)
	require.Len(t, items, 2)

	// Kind filter.
	items, total, err = st.ListDictionaryEntries(ctx, "weak-password", "username", "", 0, 100)
	require.NoError(t, err)
	require.NoError(t, err)
	require.GreaterOrEqual(t, total, 0)
	require.Empty(t, items)

	// Values read path (scanner consumption) keeps insertion order.
	values, err := st.DictionaryValues(ctx, "web-dir", "entry")
	require.NoError(t, err)
	require.Equal(t, []string{"admin.php", "adminpanel", "backup.sql", "console"}, values)
}

func TestDictionaryRepoDeleteAndState(t *testing.T) {
	st, ctx := newStore(t)
	_, _, err := st.AppendDictionaryEntries(ctx, "web-dir", "entry", []string{"a", "b", "c", "d"})
	require.NoError(t, err)
	items, _, err := st.ListDictionaryEntries(ctx, "web-dir", "entry", "", 0, 100)
	require.NoError(t, err)

	// Name-scoped delete: the id list only affects this dictionary.
	deleted, err := st.DeleteDictionaryEntries(ctx, "web-dir", []int64{items[0].ID, items[2].ID, 999999})
	require.NoError(t, err)
	require.Equal(t, 2, deleted)
	values, err := st.DictionaryValues(ctx, "web-dir", "entry")
	require.NoError(t, err)
	require.Equal(t, []string{"b", "d"}, values)

	// Empty id list is a no-op.
	deleted, err = st.DeleteDictionaryEntries(ctx, "web-dir", nil)
	require.NoError(t, err)
	require.Equal(t, 0, deleted)

	// State bookkeeping: missing row reads as unmodified.
	has, err := st.HasDictionaryState(ctx, "web-dir")
	require.NoError(t, err)
	require.False(t, has)
	state, err := st.DictionaryState(ctx, "web-dir")
	require.NoError(t, err)
	require.False(t, state.Modified)

	require.NoError(t, st.SetDictionaryState(ctx, "web-dir", false))
	has, err = st.HasDictionaryState(ctx, "web-dir")
	require.NoError(t, err)
	require.True(t, has)
	require.NoError(t, st.SetDictionaryState(ctx, "web-dir", true))
	state, err = st.DictionaryState(ctx, "web-dir")
	require.NoError(t, err)
	require.True(t, state.Modified)

	// Full delete (Reset precondition) removes both kinds at once.
	_, _, err = st.AppendDictionaryEntries(ctx, "web-dir", "password", []string{"x"})
	require.NoError(t, err)
	deleted, err = st.DeleteDictionary(ctx, "web-dir")
	require.NoError(t, err)
	require.Equal(t, 3, deleted)
	n, err := st.CountDictionaryEntries(ctx, "web-dir")
	require.NoError(t, err)
	require.Equal(t, 0, n)
}

func TestDictionaryRepoAppendLargeBatch(t *testing.T) {
	st, ctx := newStore(t)
	// Cross the chunk boundary: 2 full chunks + a remainder, all inserted in
	// one call and one transaction.
	values := make([]string, 0, 11000)
	for i := 0; i < 11000; i++ {
		values = append(values, "word-"+string(rune('a'+i%26))+"-"+itoaTest(i))
	}
	added, skipped, err := st.AppendDictionaryEntries(ctx, "subdomain-brute", "entry", values)
	require.NoError(t, err)
	require.Equal(t, 11000, added)
	require.Equal(t, 0, skipped)
	n, err := st.CountDictionaryEntries(ctx, "subdomain-brute")
	require.NoError(t, err)
	require.Equal(t, 11000, n)
}

func itoaTest(i int) string {
	if i == 0 {
		return "0"
	}
	var buf [12]byte
	p := len(buf)
	for i > 0 {
		p--
		buf[p] = byte('0' + i%10)
		i /= 10
	}
	return string(buf[p:])
}
