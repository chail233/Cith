package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/chail233/gomory"
)

const (
	RootDir           = ".cith"
	PromptDir         = RootDir + "/prompt"
	SkillsDir         = RootDir + "/skills"
	ImagesDir         = RootDir + "/images"
	DefaultConfigPath = RootDir + "/config.json"

	defaultOnebotPort                 = 2365
	defaultDesktopPort                = 2147
	defaultEnableOnebot               = true
	defaultEnableWechat               = true
	defaultWechatStorageDir           = RootDir + "/.wechatbot"
	defaultWebPort                    = 2145
	defaultWebPath                    = "/api/v1/ws"
	defaultWebLogBufferSize           = 1000
	defaultTargetGroupID              = "your_group_id"
	defaultTargetUserID               = "your_user_id"
	defaultLLMTimeout                 = 60_000
	defaultToolTimeout                = 180_000
	defaultToolChainConvergeRounds    = 10
	defaultEnableProactiveChat        = true
	defaultProactiveChatLimit         = 20
	defaultContextBudgetTokens        = 24_000
	defaultChatSummaryThresholdTokens = 12_000
	defaultEnableSessionSnapshot      = true
	defaultNotesMaxCount              = 50
	defaultEnableLongTermMemory       = true
	defaultShellGate                  = "guard"
)

type Config struct {
	OnebotPort       int       `json:"wsPort"`
	DesktopPort      int       `json:"desktopPort"`
	DesktopMarkdown  bool      `json:"desktopMarkdown"`
	WechatStorageDir string    `json:"wechatStorageDir"`
	EnableOnebot     bool      `json:"enableOnebot"`
	EnableWechat     bool      `json:"enableWechat"`
	Token            string    `json:"token"`
	Web              WebConfig `json:"web"`

	TargetGroupID []string          `json:"targetGroupId"`
	TargetUserID  []string          `json:"targetUserId"`
	SelfId        string            `json:"selfId"`
	Owner         []string          `json:"owner"`
	Members       map[string]string `json:"members"`

	Providers  map[string]ProviderConfig `json:"providers"`
	Models     map[string]ModelConfig    `json:"models"`
	LLMTimeout int                       `json:"llmTimeout"`

	ProactiveChatLimit         int  `json:"proactiveChatLimit"`
	EnableProactiveChat        bool `json:"enableProactiveChat"`
	ToolOutput                 bool `json:"toolOutput"`
	ToolTimeout                int  `json:"toolTimeout"`
	ToolChainConvergeRounds    int  `json:"toolChainConvergeRounds"`
	ContextBudgetTokens        int  `json:"contextBudgetTokens"`
	ChatSummaryThresholdTokens int  `json:"chatSummaryThresholdTokens"`
	EnableSessionSnapshot      bool `json:"enableSessionSnapshot"`
	NotesMaxCount              int  `json:"notesMaxCount"`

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

// ModelConfig 按用途（chat、vision、guard、gomory 等）引用提供商和模型。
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

// IsTarget 供适配器下载附件前和管线分发时共用。
func (cfg *Config) IsTarget(from, id string) bool {
	switch from {
	case "user":
		return len(cfg.TargetUserID) == 0 || slices.Contains(cfg.TargetUserID, id)
	case "group":
		return len(cfg.TargetGroupID) == 0 || slices.Contains(cfg.TargetGroupID, id)
	}
	return false
}

type WebConfig struct {
	Port          int    `json:"port"`
	Path          string `json:"path"`
	Token         string `json:"token"`
	LogBufferSize int    `json:"logBufferSize"`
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
	if err := cfg.validate(); err != nil {
		slog.Error("配置检查失败", "文件", path, "错误", err)
		return nil
	}
	if cfg.EnableOnebot && !configured(cfg.SelfId) {
		slog.Warn("未配置 selfId，请检查机器人 QQ 号")
	}
	if !configured(cfg.Token) || len(cfg.Token) < 8 {
		slog.Warn("接入令牌 token 未配置或过短")
	}
	if !configured(cfg.Web.Token) || len(cfg.Web.Token) < 8 {
		slog.Warn("面板令牌 web.token 未配置或过短")
	}
	current.Store(cfg)
	return cfg
}

func newDefaultConfig() *Config {
	return &Config{
		OnebotPort:       defaultOnebotPort,
		DesktopPort:      defaultDesktopPort,
		EnableOnebot:     defaultEnableOnebot,
		EnableWechat:     defaultEnableWechat,
		WechatStorageDir: defaultWechatStorageDir,
		Web: WebConfig{
			Port:          defaultWebPort,
			Path:          defaultWebPath,
			LogBufferSize: defaultWebLogBufferSize,
		},
		TargetGroupID:              []string{defaultTargetGroupID},
		TargetUserID:               []string{defaultTargetUserID},
		Members:                    make(map[string]string),
		LLMTimeout:                 defaultLLMTimeout,
		ToolTimeout:                defaultToolTimeout,
		ToolChainConvergeRounds:    defaultToolChainConvergeRounds,
		EnableProactiveChat:        defaultEnableProactiveChat,
		ProactiveChatLimit:         defaultProactiveChatLimit,
		ContextBudgetTokens:        defaultContextBudgetTokens,
		ChatSummaryThresholdTokens: defaultChatSummaryThresholdTokens,
		EnableSessionSnapshot:      defaultEnableSessionSnapshot,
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
	cfg.SelfId = "your_bot_id"
	cfg.Owner = []string{"your_owner_id"}
	cfg.Token = "your_onebot_token"
	cfg.Web.Token = "your_web_token"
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
	if !slices.ContainsFunc(cfg.Owner, configured) {
		return fmt.Errorf("owner 至少需要一个有效的管理员 ID")
	}
	if err := cfg.validateModels(); err != nil {
		return err
	}
	if cfg.TargetGroupID == nil || cfg.TargetUserID == nil {
		return fmt.Errorf("targetGroupId 和 targetUserId 必须是数组，不能为 null")
	}
	if len(cfg.TargetGroupID) > 0 && len(cfg.TargetUserID) > 0 &&
		!slices.ContainsFunc(cfg.TargetGroupID, configured) && !slices.ContainsFunc(cfg.TargetUserID, configured) {
		return fmt.Errorf("targetGroupId 或 targetUserId 至少配置一个有效 ID，空数组表示全放行")
	}
	ports := map[string]int{"desktopPort": cfg.DesktopPort, "web.port": cfg.Web.Port}
	if cfg.EnableOnebot {
		ports["wsPort"] = cfg.OnebotPort
	}
	used := make(map[int]string)
	for name, port := range ports {
		if port < 1 || port > 65535 {
			return fmt.Errorf("%s 必须在 1 到 65535 之间", name)
		}
		if other, ok := used[port]; ok {
			return fmt.Errorf("%s 与 %s 端口冲突", name, other)
		}
		used[port] = name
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
