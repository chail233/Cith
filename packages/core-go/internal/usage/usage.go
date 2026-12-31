package usage

import (
	"log/slog"
	"time"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/config"
)

type Purpose string

const (
	Chat    Purpose = "chat"
	Vision  Purpose = "vision"
	Summary Purpose = "summary"
	Gomory  Purpose = "gomory"
)

type Tokens struct {
	Reported            bool  `json:"reported"`
	InputTokens         int64 `json:"inputTokens"`
	OutputTokens        int64 `json:"outputTokens"`
	TotalTokens         int64 `json:"totalTokens"`
	ReasoningTokens     int64 `json:"reasoningTokens"`
	CacheReadTokens     int64 `json:"cacheReadTokens"`
	CacheCreationTokens int64 `json:"cacheCreationTokens"`
}

type Record struct {
	Time       time.Time `json:"time"`
	DurationMS int64     `json:"durationMs"`
	SessionID  string    `json:"sessionId"`
	Provider   string    `json:"provider"`
	Model      string    `json:"model"`
	Purpose    Purpose   `json:"purpose"`
	Tokens
}

type Request struct {
	record       Record
	providerType string
}

// Start 在请求开始时确定模型和用途。后台摘要复用聊天模型。
func Start(sessionID string, purpose Purpose) Request {
	cfg := config.Get()
	if cfg == nil {
		return Request{}
	}
	role := "chat"
	switch purpose {
	case Vision:
		role = "vision"
	case Gomory:
		role = cfg.GomoryModelRole()
	}
	spec := cfg.Models[role]
	return Request{
		record:       Record{Time: time.Now(), SessionID: sessionID, Provider: spec.Provider, Model: spec.Model, Purpose: purpose},
		providerType: cfg.Providers[spec.Provider].Type,
	}
}

// Finish 在模型返回后立即记录，写入失败不影响回复，也不触发模型重试。
func (r Request) Finish(u fantasy.Usage) {
	if r.record.Time.IsZero() {
		return
	}
	r.record.DurationMS = time.Since(r.record.Time).Milliseconds()
	r.record.Tokens = normalize(r.providerType, u)
	if err := RecordUsage(r.record); err != nil {
		slog.Error("保存模型用量失败", "用途", r.record.Purpose, "模型", r.record.Model, "错误", err)
	}
}

func normalize(providerType string, u fantasy.Usage) Tokens {
	input := u.InputTokens
	switch providerType {
	case "openai", "openai-compatible", "openrouter", "anthropic":
		input += u.CacheReadTokens + u.CacheCreationTokens
	}
	total := u.TotalTokens
	if total == 0 {
		total = input + u.OutputTokens
	}
	return Tokens{
		Reported:    u != (fantasy.Usage{}),
		InputTokens: input, OutputTokens: u.OutputTokens, TotalTokens: total,
		ReasoningTokens: u.ReasoningTokens, CacheReadTokens: u.CacheReadTokens, CacheCreationTokens: u.CacheCreationTokens,
	}
}
