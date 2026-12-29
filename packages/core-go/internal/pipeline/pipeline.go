package pipeline

import "github.com/chail233/Cith/packages/core-go/internal/adapter"

type Pipeline struct {
	handlers []func(*Context)
}

func NewPipeline() Pipeline {
	return Pipeline{
		handlers: []func(*Context){handleCommand, handleChat},
	}
}

func (p Pipeline) Run(event adapter.NormalEvent) {
	ctx := p.buildContext(event)
	if !ctx.IsTarget {
		if isPrivateApprovalCommand(&ctx) {
			handleCommand(&ctx)
		}
		return
	}
	for _, handle := range p.handlers {
		handle(&ctx)
		if ctx.Handled {
			break
		}
	}
}
