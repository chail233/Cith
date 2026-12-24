package pipeline

import (
	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/config"
)

type Pipeline struct {
	cfg *config.Config
}

func NewPipeline(cfg *config.Config) Pipeline {
	return Pipeline{cfg: cfg}
}

func (p Pipeline) Run(event adapter.NormalEvent) {
	panic("implement me")
}
