package pipeline

import (
	"context"
	"log/slog"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/agent"
	"github.com/chail233/Cith/packages/core-go/internal/config"
	"github.com/chail233/Cith/packages/core-go/internal/session"
)

func handleChat(ctx *Context) {
	thisSession := session.GlobalSessionManager.GetSession(ctx.Space)
	if !isSelfMentioned(ctx.Message) && thisSession.MsgCountWithoutReply < config.Get().ProactiveChatLimit {
		return
	}
	// 同一会话只有一个处理器可以创建或运行 Agent。
	if !thisSession.Running.CompareAndSwap(false, true) {
		return
	}
	defer thisSession.Running.Store(false)

	if thisSession.Agent == nil {
		a, err := agent.NewAgent()
		if err != nil {
			slog.Error("创建 Agent 失败", "错误", err)
			return
		}
		thisSession.Agent = a
	}
	result, err := agent.Run(context.Background(), thisSession.Agent, agent.Turn{
		NormalEvent: ctx.NormalEvent,
		Session:     thisSession,
		SenderName:  ctx.SenderName,
		IsAdmin:     ctx.IsAdmin,
	})
	if err != nil {
		slog.Error("Agent运行出错", "错误", err)
		return
	}
	ctx.Handled = true
	slog.Debug("Agent运行结束", "结果", result)
}

func isSelfMentioned(message []adapter.MessageSegment) bool {
	for _, seg := range message {
		if seg.Type == "mention" && seg.Data["isSelf"] == true {
			return true
		}
	}
	return false
}
