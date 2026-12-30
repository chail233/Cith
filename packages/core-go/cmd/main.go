package main

import (
	"context"
	"flag"
	"log/slog"
	"os"

	"github.com/chail233/Cith/packages/core-go/internal/adapter/onebot"
	"github.com/chail233/Cith/packages/core-go/internal/config"
	"github.com/chail233/Cith/packages/core-go/internal/pipeline"
	"github.com/chail233/Cith/packages/core-go/internal/session"
	"github.com/chail233/Cith/packages/core-go/internal/skills"
	"github.com/chail233/Cith/packages/core-go/internal/vision"
)

func main() {
	configPath := flag.String("config", "", "配置文件路径，默认使用启动目录下的 "+config.DefaultConfigPath)
	flag.Parse()

	for _, dir := range []string{config.PromptDir, config.SkillsDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			slog.Error("创建运行目录失败", "目录", dir, "错误", err)
			os.Exit(1)
		}
	}
	if err := skills.EnsureSkillManager(config.SkillsDir); err != nil {
		slog.Warn("初始化内置技能 skill-manager 失败", "错误", err)
	}
	if config.LoadConfig(*configPath) == nil {
		os.Exit(1)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go vision.RunCleanup(ctx, session.GlobalSessionManager.ImageReferences)

	pipe := pipeline.NewPipeline()
	onebotAdapter := onebot.NewServer(pipe)
	_ = onebotAdapter.Start()
}
