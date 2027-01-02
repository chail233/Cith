package pipeline

import "github.com/chail233/Cith/packages/core-go/internal/adapter"

type Context struct {
	adapter.NormalEvent
	SenderName string
	IsAdmin    bool
	IsTarget   bool
	Handled    bool
}

func (p Pipeline) buildContext(event adapter.NormalEvent) Context {
	if event.Adapter == nil {
		return Context{NormalEvent: event}
	}
	access := event.Adapter.ResolveAccess(event.Space, event.UserID, event.NickName)
	return Context{
		NormalEvent: event,
		SenderName:  access.SenderName,
		IsAdmin:     access.IsAdmin,
		IsTarget:    access.IsTarget,
	}
}
