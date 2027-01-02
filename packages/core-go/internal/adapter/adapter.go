package adapter

import (
	"context"

	"charm.land/fantasy"
)

type Adapter interface {
	Start(context.Context) error
	ResolveAccess(space Space, userID, nickName string) Access
	DecideChat(event NormalEvent, state ChatState) ChatDecision
	Capabilities() fantasy.ToolInfo
	SendReply(space Space, message []MessageSegment) error
}

// Access 由对应通道解析，消息和定时唤醒使用同一套身份、白名单规则。
type Access struct {
	SenderName string
	IsAdmin    bool
	IsTarget   bool
}

// ChatState 是供适配器判断是否唤醒的会话快照。
type ChatState struct {
	MsgCountWithoutReply int // 自上次 Agent 开始运行以来的聊天消息数，包含当前消息。
}

type ChatDecision uint8

const (
	RecordOnly   ChatDecision = iota // 仅记录消息
	WakeAgent                        // 唤醒 Agent，由它决定是否发言
	RequireReply                     // 唤醒 Agent 并要求回复
)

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
