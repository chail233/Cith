package agent

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/config"
)

func loadAgentConfig(t *testing.T, provider config.ProviderConfig) {
	t.Helper()
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(cwd); err != nil {
			t.Fatal(err)
		}
	})
	data, err := json.Marshal(map[string]any{
		"owner":        []string{"1"},
		"targetUserId": []string{},
		"providers":    map[string]config.ProviderConfig{"test": provider},
		"models": map[string]config.ModelConfig{
			"chat":  {Provider: "test", Model: "chat-model"},
			"guard": {Provider: "test", Model: "guard-model"},
		},
		"llmTimeout": 5000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("config.json", data, 0o600); err != nil {
		t.Fatal(err)
	}
	if config.LoadConfig("config.json") == nil {
		t.Fatal("加载 Agent 测试配置失败")
	}
}

func TestNewAgent(t *testing.T) {
	for _, kind := range []string{"openai", "anthropic", "google", "openrouter"} {
		t.Run(kind, func(t *testing.T) {
			loadAgentConfig(t, config.ProviderConfig{Type: kind, APIKey: "test-key"})
			if agent, err := NewAgent(); err != nil || agent == nil {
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

			loadAgentConfig(t, config.ProviderConfig{Type: tc.kind, BaseURL: server.URL + "/v1", APIKey: tc.key})
			agent, err := NewAgent()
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

func TestNewAgentUnknownProvider(t *testing.T) {
	loadAgentConfig(t, config.ProviderConfig{Type: "unknown"})
	if _, err := NewAgent(); err == nil {
		t.Fatal("未拒绝未知的模型提供商")
	}
}
