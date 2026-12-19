package webui

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestWriteWebAssetCompressesTextAndSkipsWhenNotAccepted(t *testing.T) {
	gin.SetMode(gin.TestMode)
	payload := []byte(strings.Repeat("console.log('xlens');\n", 200))

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/assets/app.js", nil)
	c.Request.Header.Set("Accept-Encoding", "gzip")
	writeWebAsset(c, "app.js", payload)
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Equal(t, "gzip", recorder.Header().Get("Content-Encoding"))
	require.Contains(t, recorder.Header().Get("Vary"), "Accept-Encoding")
	zr, err := gzip.NewReader(recorder.Body)
	require.NoError(t, err)
	decoded, err := io.ReadAll(zr)
	require.NoError(t, err)
	require.NoError(t, zr.Close())
	require.Equal(t, payload, decoded)

	plain := httptest.NewRecorder()
	c, _ = gin.CreateTestContext(plain)
	c.Request = httptest.NewRequest(http.MethodGet, "/assets/app.js", nil)
	writeWebAsset(c, "app.js", payload)
	require.Equal(t, http.StatusOK, plain.Code)
	require.Empty(t, plain.Header().Get("Content-Encoding"))
	require.Equal(t, payload, plain.Body.Bytes())
}

func TestWriteWebAssetDoesNotCompressTinyOrBinaryAssets(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{name: "tiny.js", data: []byte("export{}")},
		{name: "logo.png", data: []byte(strings.Repeat("png", 1000))},
	} {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest(http.MethodGet, "/assets/"+tc.name, nil)
		c.Request.Header.Set("Accept-Encoding", "gzip")
		writeWebAsset(c, tc.name, tc.data)
		require.Empty(t, recorder.Header().Get("Content-Encoding"), tc.name)
		require.Equal(t, tc.data, recorder.Body.Bytes(), tc.name)
	}
}
