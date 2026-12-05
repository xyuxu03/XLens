package storage

import (
	"context"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPGToolCommandURIRedactsPassword(t *testing.T) {
	dsn := "postgres://user:s3cr%40t@db.example:5432/xlens?sslmode=disable&search_path=xlens_test_1"
	tool, err := pgToolCommandFor(dsn)
	require.NoError(t, err)

	require.NotContains(t, tool.DSN, "s3cr")
	require.NotContains(t, tool.DSN, "user:s3cr")
	require.Contains(t, tool.DSN, "postgres://user@db.example:5432/xlens")
	require.Contains(t, tool.DSN, "options=-c%20search_path%3Dxlens_test_1")
	require.NotContains(t, tool.DSN, "search_path=xlens_test_1")

	require.Contains(t, tool.Env, "PGPASSWORD=s3cr@t")
	require.Equal(t, "s3cr@t", tool.Secret)

	// stderr from the tool must not expose either the raw or encoded form.
	output := sanitizeCommandOutput("connection failed: s3cr@t / s3cr%40t / "+dsn, dsn, tool.Secret)
	require.NotContains(t, output, "s3cr@t")
	require.NotContains(t, output, "s3cr%40t")
	require.Contains(t, output, "[redacted]")
}

func TestPGToolCommandKeywordRedactsPassword(t *testing.T) {
	dsn := `host=db.example port=5432 user=user password='p a ss\\word' dbname=xlens search_path=xlens_test_2`
	tool, err := pgToolCommandFor(dsn)
	require.NoError(t, err)

	require.NotContains(t, tool.DSN, "p a ss")
	require.NotContains(t, tool.DSN, "password=")
	require.Contains(t, tool.DSN, "dbname=xlens")
	require.Contains(t, tool.DSN, "options='-c search_path=xlens_test_2'")
	require.Contains(t, tool.Env, `PGPASSWORD=p a ss\word`)

	output := sanitizeCommandOutput(`failed with password "p a ss\word"`, tool.Secret)
	require.NotContains(t, output, "p a ss")
	require.Contains(t, output, "[redacted]")
}

func TestPGToolCommandPreservesAmbientPGPasswordWhenDSNHasNone(t *testing.T) {
	t.Setenv("PGPASSWORD", "ambient")
	tool, err := pgToolCommandFor("postgres://user@db.example:5432/xlens")
	require.NoError(t, err)
	require.Empty(t, tool.Secret)
	require.Contains(t, tool.Env, "PGPASSWORD=ambient")
}

func TestPGToolCommandKeywordQuoteRoundTrip(t *testing.T) {
	pairs, err := parseKeywordDSN(`host=db user=u password='p\'q' dbname=x`)
	require.NoError(t, err)
	require.Equal(t, []keywordPair{
		{key: "host", value: "db"},
		{key: "user", value: "u"},
		{key: "password", value: "p'q"},
		{key: "dbname", value: "x"},
	}, pairs)
}

func TestPGToolCommandURIWithoutSearchPath(t *testing.T) {
	tool, err := pgToolCommandFor("postgres://user:secret@db.example:5432/xlens")
	require.NoError(t, err)
	require.Equal(t, "postgres://user@db.example:5432/xlens", tool.DSN)
	require.Contains(t, tool.Env, "PGPASSWORD=secret")
	require.NotContains(t, tool.DSN, "secret")
	_, err = url.Parse(tool.DSN)
	require.NoError(t, err)
}

func TestBackupFailureRedactsPassword(t *testing.T) {
	if _, err := exec.LookPath("pg_dump"); err != nil {
		t.Skip("pg_dump is not installed")
	}
	destination := filepath.Join(t.TempDir(), "failed.dump")
	err := Backup(context.Background(), "postgres://user:supersecret@127.0.0.1:1/xlens", destination)
	require.Error(t, err)
	require.NotContains(t, err.Error(), "supersecret")
	_, statErr := os.Stat(destination)
	require.ErrorIs(t, statErr, os.ErrNotExist)
}

func TestSanitizeCommandOutputBoundsAndEmpty(t *testing.T) {
	require.Equal(t, "(no stderr)", sanitizeCommandOutput("   "))
	long := strings.Repeat("x", 5000)
	require.LessOrEqual(t, len(sanitizeCommandOutput(long)), 4096+len("...(truncated)"))
}
