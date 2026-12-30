package model

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"charm.land/fantasy"
	"charm.land/fantasy/providers/anthropic"
	"charm.land/fantasy/providers/google"
	"charm.land/fantasy/providers/openai"
	"charm.land/fantasy/providers/openaicompat"
	"charm.land/fantasy/providers/openrouter"
	"github.com/chail233/Cith/packages/core-go/internal/config"
	"github.com/charmbracelet/openai-go/option"
)

func New(ctx context.Context, role string) (fantasy.LanguageModel, error) {
	cfg := config.Get()
	if cfg == nil {
		return nil, fmt.Errorf("缺少 Agent 配置")
	}
	spec, ok := cfg.Models[role]
	if !ok || strings.TrimSpace(spec.Model) == "" {
		return nil, fmt.Errorf("未配置 models.%s.model", role)
	}
	settings, ok := cfg.Providers[spec.Provider]
	if !ok {
		return nil, fmt.Errorf("未配置 models.%s 的提供商 %q", role, spec.Provider)
	}

	client := &http.Client{Timeout: time.Duration(cfg.LLMTimeout) * time.Millisecond}
	provider, err := newProvider(settings, client)
	if err != nil {
		return nil, fmt.Errorf("创建提供商 %q 失败: %w", spec.Provider, err)
	}
	model, err := provider.LanguageModel(ctx, spec.Model)
	if err != nil {
		return nil, fmt.Errorf("创建模型 %q 失败: %w", spec.Model, err)
	}
	return model, nil
}

func newProvider(settings config.ProviderConfig, client *http.Client) (fantasy.Provider, error) {
	switch settings.Type {
	case "openai":
		return openai.New(
			openai.WithAPIKey(settings.APIKey),
			openai.WithBaseURL(settings.BaseURL),
			openai.WithHTTPClient(client),
		)
	case "openai-compatible":
		if settings.BaseURL == "" {
			return nil, fmt.Errorf("OpenAI 兼容接口需要配置 baseUrl")
		}
		opts := []openaicompat.Option{
			openaicompat.WithBaseURL(settings.BaseURL),
			openaicompat.WithHTTPClient(client),
		}
		if settings.APIKey != "" {
			opts = append(opts, openaicompat.WithAPIKey(settings.APIKey))
		} else {
			// 无密钥的兼容服务不能继承 SDK 从环境变量读取的 OpenAI 凭证。
			opts = append(opts, openaicompat.WithSDKOptions(option.WithHeaderDel("Authorization")))
		}
		return openaicompat.New(opts...)
	case "anthropic":
		return anthropic.New(
			anthropic.WithAPIKey(settings.APIKey),
			anthropic.WithBaseURL(settings.BaseURL),
			anthropic.WithHTTPClient(client),
		)
	case "google":
		return google.New(
			google.WithGeminiAPIKey(settings.APIKey),
			google.WithBaseURL(settings.BaseURL),
			google.WithHTTPClient(client),
		)
	case "openrouter":
		if settings.BaseURL != "" && strings.TrimRight(settings.BaseURL, "/") != openrouter.DefaultURL {
			return nil, fmt.Errorf("OpenRouter 不支持自定义 baseUrl，请使用 openai-compatible")
		}
		return openrouter.New(openrouter.WithAPIKey(settings.APIKey), openrouter.WithHTTPClient(client))
	default:
		return nil, fmt.Errorf("不支持的提供商类型 %q", settings.Type)
	}
}
