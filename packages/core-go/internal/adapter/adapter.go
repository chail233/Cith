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

type Space struct {
	From           string
	ID             string
	Channel        string
	ConversationID string
}
