package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/adapter/onebot"
	"github.com/chail233/Cith/packages/core-go/internal/agent/executor"
	"github.com/chail233/Cith/packages/core-go/internal/config"
	"github.com/chail233/Cith/packages/core-go/internal/mcp"
	"github.com/chail233/Cith/packages/core-go/internal/memory"
	"github.com/chail233/Cith/packages/core-go/internal/notes"
	"github.com/chail233/Cith/packages/core-go/internal/pipeline"
	"github.com/chail233/Cith/packages/core-go/internal/scheduler"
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
	if err := notes.GlobalManager.Load(config.RootDir+"/notes.json", config.Get().NotesMaxCount); err != nil {
		slog.Warn("加载全局笔记失败，本次运行停用笔记", "错误", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		slog.Error("服务异常退出", "错误", err)
		os.Exit(1)
	}
}

const shutdownTimeout = 15 * time.Second

func run(parent context.Context) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	if err := session.GlobalSessionManager.Load(ctx, config.RootDir+"/sessions"); err != nil {
		slog.Warn("加载会话目录失败，本次运行停用会话快照", "错误", err)
	}
	if err := memory.Start(ctx); err != nil {
		slog.Warn("启动长期记忆失败，将继续运行", "错误", err)
	}
	var workers sync.WaitGroup
	workers.Go(func() { vision.RunCleanup(ctx, session.GlobalSessionManager.ImageReferences) })

	pipe := pipeline.NewPipeline()
	onebotAdapter := onebot.NewServer(pipe)
	adapter.Register(onebot.Channel, onebotAdapter)
	defer adapter.Unregister(onebot.Channel)
	if err := scheduler.GlobalScheduler.Start(ctx, onFire); err != nil {
		slog.Warn("启动定时调度器失败，将继续运行", "错误", err)
	}
	var serveErr error
	workers.Go(func() {
		serveErr = onebotAdapter.Start(ctx)
		cancel()
	})
	<-ctx.Done()
	slog.Info("正在停止服务")
	done := make(chan struct{})
	go func() {
		defer close(done)
		executor.GlobalToolTaskManager.Shutdown()
		workers.Wait()
		scheduler.GlobalScheduler.Wait()
		session.GlobalSessionManager.Flush()
		if err := mcp.GlobalMCPManager.Close(); err != nil {
			slog.Warn("关闭 MCP 服务失败", "错误", err)
		}
		if err := memory.Close(); err != nil {
			slog.Warn("关闭长期记忆失败", "错误", err)
		}
	}()
	select {
	case <-done:
		slog.Info("服务已停止")
		return serveErr
	case <-time.After(shutdownTimeout):
		return fmt.Errorf("等待服务退出超时（%s）: %w", shutdownTimeout, context.DeadlineExceeded)
	}
}
