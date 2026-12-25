package pipeline

import (
	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/config"
)

type Pipeline struct {
	cfg      *config.Config
	handlers []func(*Context, *config.Config)
}

func NewPipeline(cfg *config.Config) Pipeline {
	pipeline := Pipeline{cfg: cfg}
	pipeline.handlers = []func(*Context, *config.Config){
		handleCommand,
		handleChat,
	}
	return pipeline
}

func (p Pipeline) Run(event adapter.NormalEvent) {
	ctx := p.buildContext(event)
	if !ctx.IsTarget {
		return
	}
	for _, handle := range p.handlers {
		handle(&ctx, p.cfg)
		if ctx.Handled {
			break
		}
	}
}
