package session

import (
	"net/url"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/adapter"
)

type Session struct {
	ID                   string
	space                adapter.Space
	messages             []fantasy.Message
	summary              string
	MsgCountWithoutReply int
}

// NewSession 使用 channel:from:id#conversationId 标识会话，转义字段中的分隔符。
func NewSession(space adapter.Space) *Session {
	id := url.QueryEscape(space.Channel) + ":" + url.QueryEscape(space.From) + ":" + url.QueryEscape(space.ID)
	if space.ConversationID != "" {
		id += "#" + url.QueryEscape(space.ConversationID)
	}
	return &Session{ID: id, space: space}
}
