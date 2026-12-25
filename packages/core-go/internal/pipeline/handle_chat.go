package pipeline

import (
	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/config"
	"github.com/chail233/Cith/packages/core-go/internal/session"
)

func handleChat(ctx *Context, cfg *config.Config) {
	thisSession := session.GlobalSessionManager.GetSession(ctx.Space)
	if !isSelfMentioned(ctx.Message) && thisSession.MsgCountWithoutReply < cfg.ProactiveChatLimit {
		return
	}

}

func isSelfMentioned(message []adapter.MessageSegment) bool {
	for _, seg := range message {
		if seg.Type == "mention" && seg.Data["isSelf"] == true {
			return true
		}
	}
	return false
}
