package pipeline

import (
	"context"
	"log/slog"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/agent"
	"github.com/chail233/Cith/packages/core-go/internal/event"
	"github.com/chail233/Cith/packages/core-go/internal/session"
)

func handleChat(parent context.Context, ctx *Context) {
	s := session.GlobalSessionManager.GetSession(ctx.Space, ctx.Adapter)
	decision := ctx.Adapter.DecideChat(ctx.NormalEvent, adapter.ChatState{
		MsgCountWithoutReply: int(s.MsgCountWithoutReply.Add(1)),
	})
	result, err := agent.Dispatch(parent, s, event.Event{
		Type:       event.UserMessage,
		Message:    fantasy.NewUserMessage(ctx.MessageJSON),
		Wake:       decision == adapter.WakeAgent || decision == adapter.RequireReply,
		NeedReply:  decision == adapter.RequireReply,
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
