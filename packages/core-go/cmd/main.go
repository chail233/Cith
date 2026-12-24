package main

import (
	"flag"
	"os"

	"github.com/chail233/Cith/packages/core-go/internal/adapter/onebot"
	"github.com/chail233/Cith/packages/core-go/internal/config"
	"github.com/chail233/Cith/packages/core-go/internal/pipeline"
)

func main() {
	configPath := flag.String("config", "", "配置文件路径，默认使用当前目录的 config.json")
	flag.Parse()

	cfg := config.LoadConfig(*configPath)
	if cfg == nil {
		os.Exit(1)
	}

	pipe := pipeline.NewPipeline(cfg)

	onebotAdapter := onebot.NewServer(cfg, pipe)
	_ = onebotAdapter.Start()
}
