package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"charm.land/fantasy"
)

func beforeLastToolBatch(messages []fantasy.Message) []fantasy.Message {
	for i, message := range slices.Backward(messages) {
		if message.Role != fantasy.MessageRoleAssistant {
			continue
		}
		for _, part := range message.Content {
			if _, ok := fantasy.AsMessagePart[fantasy.ToolCallPart](part); ok {
				return messages[:i]
			}
		}
	}
	return nil
}

// compactIfNeeded 由 PrepareMessages 持锁调用。优先折叠旧结果，再折叠旧参数。
func (s *Session) compactIfNeeded(budget int) {
	if budget <= 0 {
		return
	}
	older := beforeLastToolBatch(s.messages)
	if len(older) == 0 {
		return
	}
	total := estimateTokens(s.messages)
	if total <= budget {
		return
	}

	for _, kind := range []fantasy.ContentType{fantasy.ContentTypeToolResult, fantasy.ContentTypeToolCall} {
		for i := range older {
			msg := &older[i]
			if msg.Role != fantasy.MessageRoleAssistant && msg.Role != fantasy.MessageRoleTool {
				continue
			}
			copied := false
			for j, part := range msg.Content {
				if part == nil || part.GetType() != kind {
					continue
				}
				next := foldToolPart(part)
				if next == nil {
					continue
				}
				saved := partTokens(part) - partTokens(next)
				if saved <= 0 {
					continue
				}
				// 已交给模型的快照与历史共享 Content，修改前先复制。
				if !copied {
					msg.Content = slices.Clone(msg.Content)
					copied = true
				}
				msg.Content[j] = next
				total -= saved
				if total <= budget/5 {
					return
				}
			}
		}
	}
}

func foldToolPart(part fantasy.MessagePart) fantasy.MessagePart {
	if call, ok := fantasy.AsMessagePart[fantasy.ToolCallPart](part); ok {
		if strings.HasPrefix(call.Input, `{"_folded":`) {
			return nil
		}
		if preview := foldText(call.Input); preview != "" {
			// 参数必须保持为合法的 JSON 对象。
			data, _ := json.Marshal(map[string]string{"_folded": preview})
			call.Input = string(data)
			return call
		}
	}
	if result, ok := fantasy.AsMessagePart[fantasy.ToolResultPart](part); ok {
		if out, ok := fantasy.AsToolResultOutputType[fantasy.ToolResultOutputContentText](result.Output); ok {
			if preview := foldText(out.Text); preview != "" {
				result.Output = fantasy.ToolResultOutputContentText{Text: preview}
				return result
			}
		}
		if out, ok := fantasy.AsToolResultOutputType[fantasy.ToolResultOutputContentError](result.Output); ok && out.Error != nil {
			if preview := foldText(out.Error.Error()); preview != "" {
				result.Output = fantasy.ToolResultOutputContentError{Error: errors.New(preview)}
				return result
			}
		}
		if out, ok := fantasy.AsToolResultOutputType[fantasy.ToolResultOutputContentMedia](result.Output); ok && len(out.Data) >= foldMinChars {
			result.Output = fantasy.ToolResultOutputContentText{Text: "[已折叠媒体 " + out.MediaType + "] " + out.Text}
			return result
		}
	}
	return nil
}

const foldMinChars = 800

func foldText(text string) string {
	const head, tail = 200, 100
	if len(text) < foldMinChars {
		return ""
	}
	n := utf8.RuneCountInString(text)
	if n < foldMinChars {
		return ""
	}
	start := len(text)
	for range tail {
		_, size := utf8.DecodeLastRuneInString(text[:start])
		start -= size
	}
	return fmt.Sprintf("[已折叠] %.*s…[省略 %d 字]…%s", head, text, n-head-tail, text[start:])
}
