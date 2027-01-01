package pipeline

import (
	"context"
	"slices"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/config"
)

type Context struct {
	adapter.NormalEvent
	parent     context.Context
	SenderName string
	IsAdmin    bool
	IsTarget   bool
	Handled    bool
}

func (c *Context) runContext() context.Context {
	if c.parent == nil {
		return context.Background()
	}
	return c.parent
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
