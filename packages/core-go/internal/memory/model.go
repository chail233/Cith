package memory

import (
	"context"
	"errors"
	"strings"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/usage"
	"github.com/chail233/gomory"
)

type completer struct {
	model fantasy.LanguageModel
}

// CompleteMessages 直接调用模型，事实抽取和变更规划各自记录一次用量。
func (c completer) CompleteMessages(ctx context.Context, messages []gomory.Message) (string, error) {
	prompt := make(fantasy.Prompt, 0, len(messages))
	for _, m := range messages {
		prompt = append(prompt, fantasy.Message{
			Role:    fantasy.MessageRole(m.Role),
			Content: []fantasy.MessagePart{fantasy.TextPart{Text: m.Content}},
		})
	}
	sessionID, _ := ctx.Value(sessionKey{}).(string)
	request := usage.Start(sessionID, usage.Gomory)
	result, err := c.model.Generate(ctx, fantasy.Call{Prompt: prompt})
	if result != nil {
		request.Finish(result.Usage)
	}
	if err != nil {
		return "", err
	}
	if result == nil || strings.TrimSpace(result.Content.Text()) == "" {
		return "", errors.New("长期记忆模型未返回内容")
	}
	return result.Content.Text(), nil
}
