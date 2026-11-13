package ai

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseModelListingDataArray(t *testing.T) {
	body := []byte(`{"object":"list","data":[
		{"id":"gpt-4.1","object":"model","name":"GPT-4.1","context_window":1047576,"max_output_tokens":32768},
		{"id":"gpt-4.1-mini","object":"model"},
		{"id":""},
		{"id":"gpt-4.1-mini"}
	]}`)
	models, err := parseModelListing(body)
	require.NoError(t, err)
	require.Len(t, models, 2)
	require.Equal(t, "gpt-4.1", models[0].ID)
	require.Equal(t, "GPT-4.1", models[0].Name)
	require.Equal(t, 1047576, models[0].ContextWindow)
	require.Equal(t, 32768, models[0].MaxTokens)
	require.Equal(t, "gpt-4.1-mini", models[1].ID)
	require.Equal(t, "gpt-4.1-mini", models[1].Name) // id 兜底当 name
}

func TestParseModelListingGatewayMap(t *testing.T) {
	body := []byte(`{"models":{
		"openai/gpt-4o":{"display_name":"GPT-4o","limit":{"context":128000,"output":16384}},
		"openrouter/auto":{"top_provider":{"max_completion_tokens":8192}},
		"bad":null
	}}`)
	models, err := parseModelListing(body)
	require.NoError(t, err)
	require.Len(t, models, 2)
	byID := map[string]DiscoveredModel{}
	for _, m := range models {
		byID[m.ID] = m
	}
	require.Equal(t, "GPT-4o", byID["openai/gpt-4o"].Name)
	require.Equal(t, 128000, byID["openai/gpt-4o"].ContextWindow)
	require.Equal(t, 16384, byID["openai/gpt-4o"].MaxTokens)
	require.Equal(t, 8192, byID["openrouter/auto"].MaxTokens)
}

func TestParseModelListingRejectsUnknownShape(t *testing.T) {
	_, err := parseModelListing([]byte(`{"status":"ok"}`))
	require.ErrorIs(t, err, errDiscoveryUnavailable)
	_, err = parseModelListing([]byte(`not json`))
	require.Error(t, err)
}

func TestParseModelListingToleratesStringContextLength(t *testing.T) {
	// 金山 kspmas.form 端点把 context_length / max_completion_tokens 返回为
	// "1024k" 这类字符串 —— 不能因一个字段的类型不合而让整单解析失败。
	body := []byte(`{"object":"list","data":[
		{"id":"seed-2.1-lite","object":"model","created":1793190835,"owned_by":"ksyun","context_length":"1024k","max_completion_tokens":"256k",
		 "architecture":{"input_modalities":["文字","图片"]},"pricing":{"prompt":"0.8元","completion":"2.7元"}},
		{"id":"qwen3.8-27b","object":"model"}
	]}`)
	models, err := parseModelListing(body)
	require.NoError(t, err)
	require.Len(t, models, 2)
	byID := map[string]DiscoveredModel{}
	for _, m := range models {
		byID[m.ID] = m
	}
	require.Equal(t, 1024*1024, byID["seed-2.1-lite"].ContextWindow)
	require.Equal(t, 256*1024, byID["seed-2.1-lite"].MaxTokens)
}
