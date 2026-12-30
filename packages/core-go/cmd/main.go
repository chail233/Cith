package main

import (
	"flag"
	"log/slog"
	"os"

	"github.com/chail233/Cith/packages/core-go/internal/adapter/onebot"
	"github.com/chail233/Cith/packages/core-go/internal/config"
	"github.com/chail233/Cith/packages/core-go/internal/pipeline"
)

func main() {
	configPath := flag.String("config", "", "配置文件路径，默认使用启动目录下的 "+config.DefaultConfigPath)
	flag.Parse()

	if err := os.MkdirAll(config.PromptDir, 0o700); err != nil {
		slog.Error("创建提示词目录失败", "目录", config.PromptDir, "错误", err)
		os.Exit(1)
	}
	if config.LoadConfig(*configPath) == nil {
		os.Exit(1)
	}

	pipe := pipeline.NewPipeline()
	onebotAdapter := onebot.NewServer(pipe)
	_ = onebotAdapter.Start()
}
