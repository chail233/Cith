package Agent

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/config"
)

func TestNewAgent(t *testing.T) {
	for _, kind := range []string{"openai", "anthropic", "google", "openrouter"} {
		t.Run(kind, func(t *testing.T) {
			cfg := &config.Config{
				Providers: map[string]config.ProviderConfig{"cloud": {Type: kind, APIKey: "test-key"}},
				Models:    map[string]config.ModelConfig{"chat": {Provider: "cloud", Model: "test-model"}},
			}
			if agent, err := NewAgent(nil, cfg); err != nil || agent == nil {
				t.Fatalf("创建 Agent 失败: %v", err)
			}
		})
	}
}

func TestChatModelRequest(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "unrelated-key")
	for _, tc := range []struct {
		kind, key, auth string
	}{
		{"openai-compatible", "", ""},
		{"openai-compatible", "test-key", "Bearer test-key"},
		{"openai", "test-key", "Bearer test-key"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != tc.auth {
					t.Error("请求路径或鉴权信息错误")
				}
				var body struct{ Model string }
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Model != "chat-model" {
					t.Errorf("请求模型错误: %q, %v", body.Model, err)
				}
				w.Header().Set("Content-Type", "application/json")
				w.Write([]byte(`{"choices":[{"index":0,"message":{"role":"assistant","content":"你好"},"finish_reason":"stop"}]}`))
			}))
			defer server.Close()

			cfg := &config.Config{
				Providers: map[string]config.ProviderConfig{
					"local": {Type: tc.kind, BaseURL: server.URL + "/v1", APIKey: tc.key},
				},
				Models: map[string]config.ModelConfig{
					"chat":  {Provider: "local", Model: "chat-model"},
					"guard": {Provider: "local", Model: "guard-model"},
				},
				LLMTimeout: 5000,
			}
			agent, err := NewAgent(nil, cfg)
			if err != nil {
				t.Fatal(err)
			}
			result, err := agent.Generate(t.Context(), fantasy.AgentCall{Prompt: "你好"})
			if err != nil {
				t.Fatal(err)
			}
			if result.Response.Content.Text() != "你好" {
				t.Fatal("未收到模拟服务的回复")
			}
		})
	}
}

func TestNewAgentInvalidConfig(t *testing.T) {
	models := map[string]config.ModelConfig{"chat": {Provider: "cloud", Model: "test-model"}}
	for _, cfg := range []*config.Config{
		nil,
		{},
		{Models: models},
		{Models: models, Providers: map[string]config.ProviderConfig{"cloud": {Type: "unknown"}}},
		{Models: models, Providers: map[string]config.ProviderConfig{"cloud": {Type: "openai-compatible"}}},
	} {
		if _, err := NewAgent(nil, cfg); err == nil {
			t.Fatal("未拒绝无效的模型配置")
		}
	}
}
