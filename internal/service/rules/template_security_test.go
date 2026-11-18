package rules

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTemplateCreateRejectsSymlinkBeforeCreatingDirectories(t *testing.T) {
	data := t.TempDir()
	root := filepath.Join(data, "templates")
	outside := filepath.Join(data, "outside")
	require.NoError(t, os.MkdirAll(root, 0o755))
	require.NoError(t, os.MkdirAll(outside, 0o755))
	require.NoError(t, os.Symlink(outside, filepath.Join(root, "linked")))

	store := NewTemplateStore(root)
	_, _, err := store.Create("linked/new/sub/rule.yaml", []byte(`id: safe-rule
info:
  name: Safe rule
  severity: low
http: []
`))
	require.Error(t, err)
	require.True(t, errors.Is(err, ErrRulePath), err)
	require.NoDirExists(t, filepath.Join(outside, "new"), "no directory may be created through the symlink")
}
