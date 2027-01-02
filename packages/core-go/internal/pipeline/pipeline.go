package pipeline

import (
	"context"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
)

type Pipeline struct {
	handlers []func(context.Context, *Context)
}

func NewPipeline() Pipeline {
	return Pipeline{
		handlers: []func(context.Context, *Context){handleCommand, handleChat},
	}
}

func (p Pipeline) Run(parent context.Context, event adapter.NormalEvent) {
	ctx := p.buildContext(event)
	if !ctx.IsTarget {
		if isPrivateApprovalCommand(&ctx) {
			handleCommand(parent, &ctx)
		}
		return
	}
	for _, handle := range p.handlers {
		handle(parent, &ctx)
		if ctx.Handled {
			break
		}
	}
}
