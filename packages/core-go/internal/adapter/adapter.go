package adapter

import "charm.land/fantasy"

type Adapter interface {
	Start() error
	Capabilities() fantasy.ToolInfo
	SendReply(space Space, message []MessageSegment) error
}

type Pipeline interface {
	Run(event NormalEvent)
}

// NormalEvent 是适配器归一化后传给 buildContext 的事件。
type NormalEvent struct {
	Adapter   Adapter
	MessageID string
	Message   []MessageSegment
	Space     Space
	UserID    string
	NickName  string
}

// MessageSegment 回复方法需要的消息段参数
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
