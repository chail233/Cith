package adapter

type Adapter interface {
	Start() error
	Capabilities() []ReplySegment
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

// MessageSegment 回复方法需要的消息段参数,ReplySegment是给模型看的，这个是我们要用的
type MessageSegment struct {
	Type string         `json:"type"`
	Data map[string]any `json:"data"`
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
