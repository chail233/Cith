package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"sync/atomic"

	"github.com/chail233/gomory"
)

const (
	RootDir           = ".cith"
	PromptDir         = RootDir + "/prompt"
	SkillsDir         = RootDir + "/skills"
	ImagesDir         = RootDir + "/images"
	AttachmentsDir    = RootDir + "/attachments"
	DefaultConfigPath = RootDir + "/config.json"

	defaultLLMTimeout                 = 60_000
	defaultToolTimeout                = 180_000
	defaultContextBudgetTokens        = 24_000
	defaultChatSummaryThresholdTokens = 12_000
	defaultNotesMaxCount              = 50
	defaultEnableLongTermMemory       = true
	defaultShellGate                  = "guard"
)

type Config struct {
	OneBot OneBotConfig `json:"onebot"`

	Providers  map[string]ProviderConfig `json:"providers"`
	Models     map[string]ModelConfig    `json:"models"`
	LLMTimeout int                       `json:"llmTimeout"`

	ToolTimeout                int `json:"toolTimeout"`
	ContextBudgetTokens        int `json:"contextBudgetTokens"`
	ChatSummaryThresholdTokens int `json:"chatSummaryThresholdTokens"`
	NotesMaxCount              int `json:"notesMaxCount"`

	EnableLongTermMemory bool                `json:"enableLongTermMemory"`
	Gomory               gomory.GomoryConfig `json:"gomory"`

	ShellGate  string            `json:"shellGate"`
	MCPServers []MCPServerConfig `json:"mcpServers"`
}

// ProviderConfig 描述一套可供多个模型共用的连接配置。
type ProviderConfig struct {
	Type    string `json:"type"`
	BaseURL string `json:"baseUrl"`
	APIKey  string `json:"apiKey,omitempty"`
}

// ModelConfig 按用途（chat、vision、gomory）引用提供商和模型。
type ModelConfig struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Vision   bool   `json:"vision"` // 聊天模型能否直接接收图片
}

// GomoryModelRole 在未指定独立记忆模型时复用聊天模型。
func (cfg *Config) GomoryModelRole() string {
	if _, ok := cfg.Models["gomory"]; ok {
		return "gomory"
	}
	return "chat"
}

type MCPServerConfig struct {
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Transport   string            `json:"transport"`
	Command     string            `json:"command"`
	Args        []string          `json:"args"`
	Env         map[string]string `json:"env"`
	URL         string            `json:"url"`
	Headers     map[string]string `json:"headers"`
	Disabled    bool              `json:"disabled"`
}

var current atomic.Pointer[Config]

// Get 返回当前只读配置，首次加载成功前返回 nil。不要修改其中的 map 或切片。
func Get() *Config {
	return current.Load()
}

// LoadConfig 校验成功后原子替换配置，失败时返回 nil 并保留原配置。
func LoadConfig(path string) *Config {
	if path == "" {
		path = DefaultConfigPath
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) && path == DefaultConfigPath {
		if err := createConfigTemplate(); err != nil {
			slog.Error("创建配置模板失败", "文件", path, "错误", err)
		} else {
			slog.Info("已创建配置模板，请填写配置后重新启动", "文件", path)
		}
		return nil
	}
	if err != nil {
		slog.Error("读取配置文件失败", "错误", err)
		return nil
	}

	cfg := newDefaultConfig()
	if err := json.Unmarshal(data, cfg); err != nil {
		slog.Error("解析配置文件失败", "文件", path, "错误", err)
		return nil
	}
	// models 是动态映射，移除已停用的用途，避免旧绑定参与校验。
	delete(cfg.Models, "guard")
	if err := cfg.validate(); err != nil {
		slog.Error("配置检查失败", "文件", path, "错误", err)
		return nil
	}
	if !configured(cfg.OneBot.Token) || len(cfg.OneBot.Token) < 8 {
		slog.Warn("接入令牌 onebot.token 未配置或过短")
	}
	current.Store(cfg)
	return cfg
}

func newDefaultConfig() *Config {
	return &Config{
		OneBot:                     defaultOneBotConfig(),
		LLMTimeout:                 defaultLLMTimeout,
		ToolTimeout:                defaultToolTimeout,
		ContextBudgetTokens:        defaultContextBudgetTokens,
		ChatSummaryThresholdTokens: defaultChatSummaryThresholdTokens,
		NotesMaxCount:              defaultNotesMaxCount,
		EnableLongTermMemory:       defaultEnableLongTermMemory,
		Gomory:                     gomory.DefaultGomoryConfig(),
		ShellGate:                  defaultShellGate,
	}
}

func createConfigTemplate() error {
	if err := os.MkdirAll(RootDir, 0o700); err != nil {
		return err
	}
	file, err := os.OpenFile(DefaultConfigPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	cfg := newDefaultConfig()
	cfg.OneBot.Owner = []string{"your_owner_id"}
	cfg.OneBot.Token = "your_onebot_token"
	cfg.Providers = map[string]ProviderConfig{
		"openai": {Type: "openai", APIKey: "your_api_key"},
	}
	cfg.Models = map[string]ModelConfig{
		"chat": {Provider: "openai", Model: "your_model"},
	}
	cfg.MCPServers = []MCPServerConfig{}

	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")
	return errors.Join(encoder.Encode(cfg), file.Close())
}

func configured(value string) bool {
	value = strings.TrimSpace(value)
	return value != "" && !strings.HasPrefix(strings.ToLower(value), "your_")
}

func (cfg *Config) validate() error {
	if err := cfg.OneBot.validate(); err != nil {
		return err
	}
	if err := cfg.validateModels(); err != nil {
		return err
	}
	if cfg.LLMTimeout < 0 || cfg.ToolTimeout < 0 {
		return fmt.Errorf("llmTimeout 和 toolTimeout 不能为负数")
	}
	if cfg.ShellGate != "guard" && cfg.ShellGate != "open" {
		return fmt.Errorf("shellGate 仅支持 guard 或 open")
	}
	return nil
}

func (cfg *Config) validateModels() error {
	if _, ok := cfg.Models["chat"]; !ok {
		return fmt.Errorf("请配置 models.chat")
	}
	for name, provider := range cfg.Providers {
		if strings.TrimSpace(name) == "" {
			return fmt.Errorf("providers 中的提供商名称不能为空")
		}
		if !configured(provider.Type) {
			return fmt.Errorf("请填写 providers.%s.type", name)
		}
		if provider.Type == "openai-compatible" && provider.BaseURL == "" {
			return fmt.Errorf("请填写 providers.%s.baseUrl", name)
		}
		if provider.BaseURL != "" {
			endpoint, err := url.Parse(provider.BaseURL)
			if err != nil || endpoint.Hostname() == "" || (endpoint.Scheme != "http" && endpoint.Scheme != "https") {
				return fmt.Errorf("providers.%s.baseUrl 必须是有效的 HTTP 或 HTTPS 地址", name)
			}
		}
		switch provider.Type {
		case "openai", "anthropic", "google", "openrouter":
			if !configured(provider.APIKey) {
				return fmt.Errorf("请填写 providers.%s.apiKey", name)
			}
		}
	}
	for role, model := range cfg.Models {
		if strings.TrimSpace(role) == "" {
			return fmt.Errorf("models 中的模型用途不能为空")
		}
		if _, ok := cfg.Providers[model.Provider]; !ok {
			return fmt.Errorf("models.%s.provider 引用了未配置的提供商 %q", role, model.Provider)
		}
		if !configured(model.Model) {
			return fmt.Errorf("请填写 models.%s.model", role)
		}
	}
	return nil
}
