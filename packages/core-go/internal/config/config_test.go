package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestFirstRunConfig(t *testing.T) {
	t.Chdir(t.TempDir())
	if LoadConfig("") != nil {
		t.Fatal("首次启动应等待用户填写配置")
	}
	const path = ".cith/config.json"
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil || len(cfg.OneBot.Owner) == 0 || cfg.Models["chat"].Provider == "" {
		t.Fatal("默认配置模板缺少管理员或聊天模型")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"desktopPort", "desktopMarkdown", "wechatStorageDir", "enableOnebot", "enableWechat", "web", "selfId", "toolOutput", "toolChainConvergeRounds"} {
		if _, ok := fields[key]; ok {
			t.Errorf("模板不应包含已移除的配置项 %s", key)
		}
	}
	for _, key := range []string{"wsPort", "token", "owner", "members", "targetGroupId", "targetUserId", "enableProactiveChat", "proactiveChatLimit"} {
		if _, ok := fields[key]; ok {
			t.Errorf("OneBot 配置项 %s 不应出现在顶层", key)
		}
	}
	if cfg.OneBot.WSPort != defaultOnebotPort || cfg.OneBot.EnableProactiveChat != defaultEnableProactiveChat ||
		cfg.OneBot.ProactiveChatLimit != defaultProactiveChatLimit || cfg.OneBot.Token == "" ||
		cfg.ToolTimeout != defaultToolTimeout || cfg.ShellGate != defaultShellGate ||
		cfg.ContextBudgetTokens != defaultContextBudgetTokens ||
		cfg.OneBot.Members == nil || string(fields["mcpServers"]) != "[]" {
		t.Fatalf("模板缺少配置项或默认值错误：%s", data)
	}
	cfg.OneBot.Owner = []string{"42"}
	cfg.OneBot.TargetUserID = []string{"42"}
	chat := cfg.Models["chat"]
	provider := cfg.Providers[chat.Provider]
	provider.APIKey = "test-key"
	cfg.Providers[chat.Provider] = provider
	chat.Model = "test-model"
	cfg.Models["chat"] = chat
	if err := cfg.validate(); err != nil {
		t.Fatalf("填写必要配置后应通过校验：%v", err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if LoadConfig("") != nil {
		t.Fatal("损坏的配置应加载失败")
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "{" {
		t.Fatal("不应覆盖已有配置")
	}
}

func TestLoadConfig(t *testing.T) {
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
	write := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const base = `{
		"providers":{"local":{"type":"openai-compatible","baseUrl":"http://localhost:8081/v1"}},
		"models":{"chat":{"provider":"local","model":"test"}},
		"onebot":{"targetUserId":[],`
	if err := os.Mkdir(".cith", 0o700); err != nil {
		t.Fatal(err)
	}
	write(".cith/config.json", base+`"owner":["9007199254740993"]}}`)
	write("custom.json", base+`"owner":["alice","42"],"wsPort":2145,"enableProactiveChat":false,"proactiveChatLimit":0},"toolTimeout":0}`)
	cfg := LoadConfig("custom.json")
	if cfg == nil || !slices.Equal(cfg.OneBot.Owner, []string{"alice", "42"}) ||
		cfg.ToolTimeout != 0 || cfg.OneBot.WSPort != 2145 || cfg.OneBot.EnableProactiveChat || cfg.OneBot.ProactiveChatLimit != 0 {
		t.Fatal("指定路径、配置覆盖或默认值错误")
	}
	if Get() != cfg {
		t.Fatal("加载成功后未发布配置")
	}
	reloaded := LoadConfig("")
	if reloaded == nil || reloaded.OneBot.Owner[0] != "9007199254740993" ||
		!reloaded.OneBot.EnableProactiveChat || reloaded.OneBot.ProactiveChatLimit != defaultProactiveChatLimit {
		t.Fatal("工作目录默认路径或字符串 ID 解析错误")
	}
	if Get() != reloaded || cfg.OneBot.Owner[0] != "alice" {
		t.Fatal("重新加载应替换配置并保留旧快照的内容")
	}
	path := filepath.Join(t.TempDir(), "invalid.json")
	if LoadConfig(path) != nil || Get() != reloaded {
		t.Fatal("指定文件缺失时应加载失败并保留当前配置")
	}
	for _, data := range []string{
		`{`, `null`, base + `"owner":1}}`, base + `"owner":"alice"}}`, base + `"owner":["alice",42]}}`,
		base + `"owner":["your_owner_qq"]}}`,
		base + `"owner":["1"],"wsPort":0}}`, base + `"owner":["1"],"wsPort":65536}}`,
		base + `"owner":["1"]},"shellGate":"invalid"}`, base + `"owner":["1"]},"toolTimeout":-1}`,
		base + `"owner":["1"],"targetGroupId":null}}`,
		`{"onebot":{"owner":["1"],"targetUserId":[]},"aiApiKey":"test","chatModel":"test","llmApiUrl":"https://example.com/v1"}`,
	} {
		write(path, data)
		if LoadConfig(path) != nil {
			t.Errorf("未拒绝无效配置 %s", data)
		}
		if Get() != reloaded {
			t.Fatal("无效配置不应替换当前配置")
		}
		got, err := os.ReadFile(path)
		if err != nil || string(got) != data {
			t.Fatal("无效配置不应被覆盖")
		}
	}
}

func TestLoadModelBindings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	data := `{
		"onebot": {"owner": ["1"], "targetUserId": []},
		"providers": {
			"cloud": {"type":"anthropic","apiKey":"test-key"},
			"local": {"type":"openai-compatible","baseUrl":"http://localhost:11434/v1"}
		},
		"models": {
			"chat": {"provider":"cloud","model":"chat-model"},
			"vision": {"provider":"cloud","model":"vision-model"},
			"gomory": {"provider":"local","model":"memory-model"}
		}
	}`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := LoadConfig(path)
	if cfg == nil {
		t.Fatal("多提供商配置加载失败")
	}
	if cfg.Models["chat"].Provider != cfg.Models["vision"].Provider ||
		cfg.Providers[cfg.Models["chat"].Provider].APIKey != "test-key" ||
		cfg.Providers[cfg.Models["gomory"].Provider].BaseURL != "http://localhost:11434/v1" ||
		cfg.Models["gomory"].Model != "memory-model" {
		t.Fatal("模型用途与提供商映射错误")
	}
}

func TestRemovedGuardModel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	data := `{"onebot":{"owner":["1"],"targetUserId":[]},
		"providers":{"local":{"type":"openai-compatible","baseUrl":"http://localhost"}},
		"models":{"chat":{"provider":"local","model":"test"},"guard":{"provider":"missing"}}}`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := LoadConfig(path)
	if cfg == nil {
		t.Fatal("已移除的模型用途不应影响配置加载")
	}
	if _, ok := cfg.Models["guard"]; ok {
		t.Fatal("已移除的模型用途不应出现在运行配置中")
	}
}

func TestInvalidModelBindings(t *testing.T) {
	local := ProviderConfig{Type: "openai-compatible", BaseURL: "http://localhost:11434/v1"}
	chat := ModelConfig{Provider: "local", Model: "test"}
	for _, tc := range []struct {
		name     string
		provider ProviderConfig
		models   map[string]ModelConfig
	}{
		{"缺少聊天模型", local, map[string]ModelConfig{"vision": chat}},
		{"缺少提供商类型", ProviderConfig{}, map[string]ModelConfig{"chat": chat}},
		{"缺少兼容接口地址", ProviderConfig{Type: "openai-compatible"}, map[string]ModelConfig{"chat": chat}},
		{"无效地址", ProviderConfig{Type: "openai-compatible", BaseURL: "file:///test"}, map[string]ModelConfig{"chat": chat}},
		{"缺少密钥", ProviderConfig{Type: "openai"}, map[string]ModelConfig{"chat": chat}},
		{"缺少模型名", local, map[string]ModelConfig{"chat": {Provider: "local"}}},
		{"引用未知提供商", local, map[string]ModelConfig{"chat": chat, "vision": {Provider: "missing", Model: "test"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Config{Providers: map[string]ProviderConfig{"local": tc.provider}, Models: tc.models}
			if cfg.validateModels() == nil {
				t.Fatal("未拒绝无效模型配置")
			}
		})
	}
}
