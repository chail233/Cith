package session

import (
	"net/url"
	"slices"
	"sync"
	"sync/atomic"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/config"
)

type Session struct {
	msgLock sync.Mutex

	ID                   string
	Space                adapter.Space
	pendingMsg           []fantasy.Message
	pendingReply         bool // 待合并消息中是否有新的回复请求
	messages             []fantasy.Message
	Summary              string
	summarizing          bool
	MsgCountWithoutReply atomic.Int32
	Running              bool
	NeedReply            bool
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

func (s *Session) AppendMessage(msg ...fantasy.Message) {
	s.msgLock.Lock()
	defer s.msgLock.Unlock()
	s.messages = append(s.messages, msg...)
}

// ReceiveMessage 记录用户消息，返回当前调用方是否需要启动 Agent。
func (s *Session) ReceiveMessage(msg fantasy.Message, needReply bool) bool {
	s.msgLock.Lock()
	defer s.msgLock.Unlock()

	if needReply {
		s.NeedReply = true
	}
	if s.Running {
		s.pendingMsg = append(s.pendingMsg, msg)
		s.pendingReply = s.pendingReply || needReply
		return false
	}
	s.messages = append(s.messages, msg)
	s.Running = needReply
	return needReply
}

// 调用方须持有 msgLock。
func (s *Session) mergePending() {
	s.messages = append(s.messages, s.pendingMsg...)
	s.pendingMsg = nil
	s.pendingReply = false
}

// PrepareMessages 在同一把锁下读取历史和对应的摘要。
func (s *Session) PrepareMessages() ([]fantasy.Message, string, bool) {
	s.msgLock.Lock()
	defer s.msgLock.Unlock()
	s.mergePending()
	if cfg := config.Get(); cfg != nil {
		s.compactIfNeeded(cfg.ContextBudgetTokens)
	}
	return slices.Clone(s.messages), s.Summary, s.NeedReply
}

func (s *Session) MarkReplied() {
	s.msgLock.Lock()
	defer s.msgLock.Unlock()
	s.NeedReply = s.pendingReply
}

// NextStream 在同一把锁下判断是否续跑，避免退出时漏掉新消息。
func (s *Session) NextStream() bool {
	s.msgLock.Lock()
	defer s.msgLock.Unlock()
	if s.NeedReply {
		return true
	}
	s.mergePending()
	s.Running = false
	return false
}

// AbortRun 出错时保留消息并释放会话，等待下次触发。
func (s *Session) AbortRun() {
	s.msgLock.Lock()
	defer s.msgLock.Unlock()
	s.mergePending()
	s.Running = false
}

func (s *Session) GetMessage() []fantasy.Message {
	s.msgLock.Lock()
	defer s.msgLock.Unlock()
	return slices.Clone(s.messages)
}
