package session

import (
	"reflect"
	"testing"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/event"
)

func TestEventWakeWithoutReply(t *testing.T) {
	s := NewSession(adapter.Space{ID: "42"}, nil)
	chat := event.Event{Type: event.UserMessage, Message: fantasy.NewUserMessage("闲聊")}
	if s.ReceiveEvent(chat) || len(s.GetMessage()) != 1 {
		t.Fatal("空闲时的普通消息应直接记录，不唤醒 Agent")
	}

	done := event.Event{Type: event.ToolCompleted, Message: fantasy.NewUserMessage("任务完成"), Wake: true}
	if !s.ReceiveEvent(done) || !s.NextStream() {
		t.Fatal("工具完成事件应能唤醒空闲会话")
	}
	messages, _, needReply, _ := s.PrepareMessages()
	if needReply || !reflect.DeepEqual(messages, []fantasy.Message{chat.Message, done.Message}) {
		t.Fatal("工具完成事件应进入历史，但不强制回复")
	}

	rejected := event.Event{Type: event.ToolRejected, Message: fantasy.NewUserMessage("审批拒绝"), Wake: true}
	if s.ReceiveEvent(chat) || s.ReceiveEvent(rejected) {
		t.Fatal("运行中收到事件不应启动第二个 Run")
	}
	call := fantasy.Message{Role: "assistant", Content: []fantasy.MessagePart{fantasy.ToolCallPart{ToolCallID: "1", ToolName: "finish_turn", Input: "{}"}}}
	result := fantasy.Message{Role: "tool", Content: []fantasy.MessagePart{fantasy.ToolResultPart{ToolCallID: "1", Output: fantasy.ToolResultOutputContentText{Text: "本轮已结束"}}}}
	s.AppendMessage(call, result)
	if !s.NextStream() {
		t.Fatal("收尾时应为待处理的唤醒事件续跑")
	}
	messages, _, needReply, _ = s.PrepareMessages()
	want := []fantasy.Message{chat.Message, done.Message, call, result, chat.Message, rejected.Message}
	if needReply || !reflect.DeepEqual(messages, want) {
		t.Fatal("排队的事件应按接收顺序追加在完整的工具回执之后")
	}
	if s.NextStream() || s.Running {
		t.Fatal("事件消费后不应重复唤醒")
	}
}

func TestReplyAppliesOnlyToConsumedEvents(t *testing.T) {
	s := NewSession(adapter.Space{ID: "42"}, nil)
	e := event.Event{Type: event.UserMessage, Message: fantasy.NewUserMessage("请回复"), NeedReply: true}
	if !s.ReceiveEvent(e) || !s.NextStream() {
		t.Fatal("要求回复的事件应自动唤醒会话")
	}
	_, _, _, signal := s.PrepareMessages()
	select {
	case <-signal:
		t.Fatal("已消费的回复请求不应打断本步工具")
	default:
	}
	s.ReceiveEvent(e)
	select {
	case <-signal:
	default:
		t.Fatal("新追问应立即释放本步工具等待")
	}
	s.MarkReplied()
	if s.NeedReply || !s.NextStream() {
		t.Fatal("当前回复应清除已消费的回复需求，并为新事件续跑")
	}
	messages, _, needReply, nextSignal := s.PrepareMessages()
	if !needReply || len(messages) != 2 {
		t.Fatal("消费新事件时应重新要求回复")
	}
	select {
	case <-nextSignal:
		t.Fatal("上一步的信号不应影响新一步的工具")
	default:
	}
}
