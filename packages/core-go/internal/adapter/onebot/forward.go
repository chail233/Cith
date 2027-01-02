package onebot

import (
	"context"
	"encoding/json"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
)

const (
	maxForwardDepth = 3
	maxForwardNodes = 100
)

type forwardNode struct {
	MessageEvent
	Content  json.RawMessage `json:"content"`
	Nickname string          `json:"nickname"`
	Type     string          `json:"type"`
	Data     json.RawMessage `json:"data"`
}

// 转发内容仅作为原消息的嵌套数据，避免里面的命令和 @ 触发新一轮分发。
func (in *incoming) forward(ctx context.Context, data map[string]any, depth int) map[string]any {
	if !in.allowed {
		return map[string]any{}
	}
	if depth >= maxForwardDepth || in.nodes >= maxForwardNodes || ctx.Err() != nil {
		return map[string]any{"truncated": true}
	}
	var result struct {
		Messages []forwardNode `json:"messages"`
	}
	if content, ok := data["content"].([]any); ok && len(content) > 0 {
		raw, _ := json.Marshal(content)
		if json.Unmarshal(raw, &result.Messages) != nil {
			result.Messages = nil
		}
	}
	if id, _ := data["id"].(string); len(result.Messages) == 0 && id != "" {
		resp, err := in.server.CallAction(ctx, "get_forward_msg", map[string]string{"id": id})
		if err != nil || json.Unmarshal(resp.Data, &result) != nil {
			return map[string]any{"error": "合并转发不可用"}
		}
	}
	out := make(map[string]any)
	var messages []map[string]any
	for _, node := range result.Messages {
		if in.nodes >= maxForwardNodes || ctx.Err() != nil {
			out["truncated"] = true
			break
		}
		in.nodes++
		if node.Type == "node" {
			if err := json.Unmarshal(node.Data, &node); err != nil {
				continue
			}
		}
		event := node.MessageEvent
		event.SelfID = in.selfID
		if len(event.Message) == 0 {
			event.Message = node.Content
		}
		segments, err := normalizeMessage(event)
		if err != nil || len(segments) == 0 {
			continue
		}
		in.prepare(ctx, segments, depth+1)
		sender := event.Sender
		if sender.UserID == "" {
			sender.UserID = event.UserID
		}
		if sender.Nickname == "" {
			sender.Nickname = node.Nickname
		}
		messages = append(messages, modelMessage(adapter.NormalEvent{
			MessageID: string(event.MessageID), UserID: string(sender.UserID),
			NickName: sender.Nickname, Message: segments,
		}, event.Time, in.members))
	}
	if len(messages) == 0 {
		out["error"] = "合并转发不可用"
	} else {
		out["messages"] = messages
	}
	return out
}
