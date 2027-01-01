package adapter

import (
	"context"

	"charm.land/fantasy"
)

type Adapter interface {
	Start(context.Context) error
	Capabilities() fantasy.ToolInfo
	SendReply(space Space, message []MessageSegment) error
}

type Pipeline interface {
	Run(context.Context, NormalEvent)
}

// NormalEvent 是适配器归一化后传给 buildContext 的事件。
type NormalEvent struct {
	Adapter     Adapter
	MessageID   string
	Message     []MessageSegment
	MessageJSON string // 由适配器生成，直接作为模型的用户消息内容。
	Space       Space
	UserID      string
	NickName    string
}

// ResolveName 优先使用成员映射中的名称，其次使用通道提供的昵称。
func ResolveName(id string, members map[string]string, fallbackName string) string {
	if name := members[id]; id != "" && name != "" {
		return name
	}
	if fallbackName != "" {
		return fallbackName
	}
	return "未知"
}

type MessageSegment struct {
	Type string         `json:"type"`
	Data map[string]any `json:"data"`
}

type Space struct {
	From           string
	ID             string
	Channel        string
	ConversationID string
}
