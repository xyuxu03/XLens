package scan

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDeleteProjectScreenshotsConfinedToProject(t *testing.T) {
	data := t.TempDir()
	svc := NewScreenshotService(nil, nil, nil, nil, nil, data)
	projectDir := filepath.Join(data, "screenshots", "proj_delete")
	otherDir := filepath.Join(data, "screenshots", "proj_other")
	require.NoError(t, os.MkdirAll(projectDir, 0o700))
	require.NoError(t, os.MkdirAll(otherDir, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(projectDir, "capture.png"), []byte("png"), 0o600))

	require.NoError(t, svc.DeleteProject(context.Background(), "proj_delete"))
	require.NoDirExists(t, projectDir)
	require.DirExists(t, otherDir)
	for _, invalid := range []string{"", "other", "proj_../outside", "proj_/absolute", "proj_a/b"} {
		require.Error(t, svc.DeleteProject(context.Background(), invalid), invalid)
	}
	require.DirExists(t, otherDir)
}

func TestDeleteProjectScreenshotsRejectsProjectSymlink(t *testing.T) {
	data := t.TempDir()
	outside := filepath.Join(data, "outside")
	require.NoError(t, os.MkdirAll(outside, 0o700))
	marker := filepath.Join(outside, "keep")
	require.NoError(t, os.WriteFile(marker, []byte("keep"), 0o600))
	root := filepath.Join(data, "screenshots")
	require.NoError(t, os.MkdirAll(root, 0o700))
	require.NoError(t, os.Symlink(outside, filepath.Join(root, "proj_linked")))

	svc := NewScreenshotService(nil, nil, nil, nil, nil, data)
	require.Error(t, svc.DeleteProject(context.Background(), "proj_linked"))
	require.FileExists(t, marker)
}
