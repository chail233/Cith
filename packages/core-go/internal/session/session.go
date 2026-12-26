package session

import (
	"net/url"
	"sync/atomic"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/adapter"
)

type Session struct {
	ID                   string
	Space                adapter.Space
	Messages             []fantasy.Message
	Summary              string
	MsgCountWithoutReply int
	Running              atomic.Bool
	Agent                fantasy.Agent
}

// NewSession 使用 channel:from:id#conversationId 标识会话，转义字段中的分隔符。
func NewSession(space adapter.Space) *Session {
	id := url.QueryEscape(space.Channel) + ":" + url.QueryEscape(space.From) + ":" + url.QueryEscape(space.ID)
	if space.ConversationID != "" {
		id += "#" + url.QueryEscape(space.ConversationID)
	}
	return &Session{ID: id, Space: space}
}
