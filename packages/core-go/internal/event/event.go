package event

import "charm.land/fantasy"

type EventType string

const (
	UserMessage   EventType = "user_message"
	ToolCompleted EventType = "tool_completed"
	ToolRejected  EventType = "tool_rejected"
	Scheduled     EventType = "scheduled"
)

type Event struct {
	Type      EventType
	Message   fantasy.Message
	Wake      bool // 是否需要唤醒或续跑 Agent
	NeedReply bool // 是否要求 Agent 成功调用一次 send_message

	UserID     string
	SenderName string
	IsAdmin    bool
}
