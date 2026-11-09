package service

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPoCStoreLifecycle(t *testing.T) {
	store := NewPoCStore(t.TempDir())
	source := `from xing.core.BasePlugin import BasePlugin
class Plugin(BasePlugin):
    def __init__(self):
        self.vul_name = "Demo SQLi"
        self.app_name = "DemoApp"
        self.severity = "High"
        self.plugin_type = "poc"
        self.scheme = [SchemeType.HTTPS, SchemeType.HTTP]
`
	require.NoError(t, store.Save("demo.py", source))
	items, err := store.List(context.Background(), "demoapp")
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, "Demo SQLi", items[0].VulName)
	content, err := store.Source("demo.py")
	require.NoError(t, err)
	require.Equal(t, source, content)
	var buf bytes.Buffer
	require.NoError(t, store.Export([]string{"demo.py"}, &buf))
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	require.NoError(t, err)
	require.Len(t, zr.File, 1)
	file, err := zr.File[0].Open()
	require.NoError(t, err)
	exported, err := io.ReadAll(file)
	require.NoError(t, err)
	require.Equal(t, source, string(exported))
	require.Error(t, store.Save("../escape.py", source))
	deleted, err := store.Delete([]string{"demo.py"})
	require.NoError(t, err)
	require.Equal(t, 1, deleted)
}
