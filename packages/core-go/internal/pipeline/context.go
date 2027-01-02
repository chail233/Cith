package pipeline

import (
	"slices"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/config"
)

type Context struct {
	adapter.NormalEvent
	SenderName string
	IsAdmin    bool
	IsTarget   bool
	Handled    bool
}

func (p Pipeline) buildContext(event adapter.NormalEvent) Context {
	cfg := config.Get()
	if cfg == nil {
		return Context{NormalEvent: event}
	}
	ctx := Context{
		NormalEvent: event,
		SenderName:  adapter.ResolveName(event.UserID, cfg.Members, event.NickName),
		IsAdmin:     slices.Contains(cfg.Owner, event.UserID),
		IsTarget:    cfg.IsTarget(event.Space.From, event.Space.ID),
	}
	return ctx
}
