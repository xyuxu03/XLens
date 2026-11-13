package ai

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestExtractAnswerPrefix(t *testing.T) {
	tests := []struct {
		name     string
		raw      string
		want     string
		complete bool
	}{
		{name: "empty", raw: "", want: ""},
		{name: "tool call is not an answer", raw: `{"tool":"recon_start","args":{}}`},
		{name: "nested answer in args must be ignored", raw: `{"tool":"search_assets","args":{"search":"\"answer\"","limit":1}}`},
		{name: "key only", raw: `{"answer"`, want: ""},
		{name: "key and colon", raw: `{"answer":`, want: ""},
		{name: "open quote", raw: `{"answer": "`, want: ""},
		{name: "partial text", raw: `{"answer": "你好`, want: "你好"},
		{name: "complete text", raw: `{"answer": "你好，世界"}`, want: "你好，世界", complete: true},
		{name: "plain ascii complete", raw: `{"answer":"hi"}`, want: "hi", complete: true},
		{name: "escaped newline complete", raw: `{"answer":"a\nb"}`, want: "a\nb", complete: true},
		{name: "partial escape waits", raw: `{"answer":"a\`, want: "a"},
		{name: "partial unicode escape waits", raw: `{"answer":"a\u4f`, want: "a"},
		{name: "unicode escape complete", raw: `{"answer":"你好"}`, want: "你好", complete: true},
		{name: "surrogate pair", raw: `{"answer":"😀"}`, want: "😀", complete: true},
		{name: "lone high surrogate", raw: `{"answer":"\ud83d"}`, want: "�", complete: true},
		{name: "markdown fence", raw: "```json\n{\"answer\": \"ok\"}\n```", want: "ok", complete: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, complete := extractAnswerPrefix(tc.raw)
			require.Equal(t, tc.want, got)
			require.Equal(t, tc.complete, complete)
		})
	}
}

// TestExtractAnswerPrefixMonotonic guards the incremental contract: every
// prefix of a stream must be a prefix of the final decoded answer.
func TestExtractAnswerPrefixMonotonic(t *testing.T) {
	const payload = `{"answer":"启动\tscan \"xfyun\"\n完成你"}`
	var last string
	for i := 0; i <= len(payload); i++ {
		got, _ := extractAnswerPrefix(payload[:i])
		require.Truef(t, len(got) >= len(last), "prefix shrank at %d: %q -> %q", i, last, got)
		require.Truef(t, len(got) <= len(last)+3, "prefix jumped at %d: %q -> %q", i, last, got)
		last = got
	}
	require.Equal(t, "启动\tscan \"xfyun\"\n完成你", last)
}
