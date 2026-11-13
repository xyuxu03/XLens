package fingerprint

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBuiltinARLRules(t *testing.T) {
	names := MatchBuiltinHTML(`<html><head><title>致远OA M3 Server</title></head><body>seeyon</body></html>`)
	require.Contains(t, names, "致远OA M3 Server")
	require.NotEmpty(t, names)
}
