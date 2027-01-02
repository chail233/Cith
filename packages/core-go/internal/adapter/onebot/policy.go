package onebot

import (
	"slices"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/config"
)

func (*Server) ResolveAccess(space adapter.Space, userID, nickName string) adapter.Access {
	cfg := config.Get()
	if cfg == nil || space.Channel != Channel {
		return adapter.Access{}
	}
	return adapter.Access{
		SenderName: adapter.ResolveName(userID, cfg.OneBot.Members, nickName),
		IsAdmin:    slices.Contains(cfg.OneBot.Owner, userID),
		IsTarget:   cfg.OneBot.IsTarget(space.From, space.ID),
	}
}

// DecideChat 私聊和群内提及自己必须回复，普通群消息达到阈值时仅唤醒。
func (*Server) DecideChat(event adapter.NormalEvent, state adapter.ChatState) adapter.ChatDecision {
	if event.Space.Channel != Channel {
		return adapter.RecordOnly
	}
	switch event.Space.From {
	case "user":
		return adapter.RequireReply
	case "group":
		for _, seg := range event.Message {
			if seg.Type == "mention" && seg.Data["isSelf"] == true {
				return adapter.RequireReply
			}
		}
		if cfg := config.Get(); cfg != nil && cfg.OneBot.EnableProactiveChat {
			limit := cfg.OneBot.ProactiveChatLimit
			if limit > 0 && state.MsgCountWithoutReply >= limit {
				return adapter.WakeAgent
			}
		}
	}
	return adapter.RecordOnly
}
