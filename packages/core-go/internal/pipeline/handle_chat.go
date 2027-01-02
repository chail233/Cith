package pipeline

import (
	"context"
	"log/slog"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/agent"
	"github.com/chail233/Cith/packages/core-go/internal/config"
	"github.com/chail233/Cith/packages/core-go/internal/event"
	"github.com/chail233/Cith/packages/core-go/internal/session"
)

func handleChat(parent context.Context, ctx *Context) {
	s := session.GlobalSessionManager.GetSession(ctx.Space, ctx.Adapter)
	cfg := config.Get()
	needReply := ctx.Space.From == "user" || isSelfMentioned(ctx.Message)
	wake := needReply
	if !needReply && ctx.Space.From == "group" && cfg.EnableProactiveChat && cfg.ProactiveChatLimit > 0 {
		wake = int(s.MsgCountWithoutReply.Add(1)) >= cfg.ProactiveChatLimit
	}
	result, err := agent.Dispatch(parent, s, event.Event{
		Type:       event.UserMessage,
		Message:    fantasy.NewUserMessage(ctx.MessageJSON),
		Wake:       wake,
		NeedReply:  needReply,
		UserID:     ctx.UserID,
		SenderName: ctx.SenderName,
		IsAdmin:    ctx.IsAdmin,
	})
	if err != nil {
		if parent.Err() == nil {
			slog.Error("Agent 运行出错", "错误", err)
		}
		return
	}
	if result == nil {
		return
	}
	ctx.Handled = true
	slog.Debug("Agent 运行结束", "结果", result)
}

func isSelfMentioned(message []adapter.MessageSegment) bool {
	for _, seg := range message {
		if seg.Type == "mention" && seg.Data["isSelf"] == true {
			return true
		}
	}
	return false
}
