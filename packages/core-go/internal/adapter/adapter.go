package adapter

type Adapter interface {
	Start() error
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

type MessageSegment struct {
	Type string
	Data map[string]any
}

// ReplySegment 描述当前通道支持发送的一种消息段。
type ReplySegment struct {
	Type        string         `json:"type"`        // 消息段类型
	Description string         `json:"description"` // 给模型看的用途说明
	Data        map[string]any `json:"data"`        // 消息段 data 字段的 JSON Schema
}

type Space struct {
	From           string
	ID             string
	Channel        string
	ConversationID string
}
