package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/adapter/onebot"
	"github.com/chail233/Cith/packages/core-go/internal/agent/executor"
	"github.com/chail233/Cith/packages/core-go/internal/background"
	"github.com/chail233/Cith/packages/core-go/internal/config"
	"github.com/chail233/Cith/packages/core-go/internal/mcp"
	"github.com/chail233/Cith/packages/core-go/internal/memory"
	"github.com/chail233/Cith/packages/core-go/internal/notes"
	"github.com/chail233/Cith/packages/core-go/internal/pipeline"
	"github.com/chail233/Cith/packages/core-go/internal/session"
	"github.com/chail233/Cith/packages/core-go/internal/skills"
	"github.com/chail233/Cith/packages/core-go/internal/vision"
	"golang.org/x/sync/errgroup"
)

const (
	shutdownTimeout        = 15 * time.Second
	maxConcurrentSummaries = 4
	maxConcurrentTools     = 16
	maxConcurrentWakes     = 16
)

type Runtime struct {
	configPath string
}

func NewRuntime(configPath string) *Runtime {
	return &Runtime{configPath: configPath}
}

func (r *Runtime) Run(parent context.Context) error {
	if err := parent.Err(); err != nil {
		return err
	}
	if err := r.initStorage(); err != nil {
		return err
	}
	services, ctx := errgroup.WithContext(parent)
	summaries := background.New(ctx, maxConcurrentSummaries)
	tools := background.New(ctx, maxConcurrentTools)
	executor.GlobalToolTaskManager = executor.NewToolTaskManager(tools)
	if err := session.GlobalSessionManager.Load(config.RootDir+"/sessions", summaries); err != nil {
		slog.Warn("加载会话目录失败，本次运行停用会话快照", "错误", err)
	}
	if err := memory.Start(ctx); err != nil {
		slog.Warn("启动长期记忆失败，将继续运行", "错误", err)
	}

	bot := onebot.NewServer(pipeline.NewPipeline())
	adapter.Register(onebot.Channel, bot)
	defer adapter.Unregister(onebot.Channel)

	startScheduler(ctx, services)
	services.Go(func() error {
		vision.RunCleanup(ctx, session.GlobalSessionManager.ImageReferences)
		return nil
	})
	services.Go(func() error {
		if err := bot.Start(ctx); err != nil {
			return fmt.Errorf("OneBot 服务异常: %w", err)
		}
		if ctx.Err() == nil {
			return errors.New("OneBot 服务意外停止")
		}
		return nil
	})

	<-ctx.Done()
	return shutdown(services, tools, summaries)
}

func (r *Runtime) initStorage() error {
	for _, dir := range []string{config.PromptDir, config.SkillsDir} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return fmt.Errorf("创建运行目录 %s 失败: %w", dir, err)
		}
	}
	if err := skills.EnsureSkillManager(config.SkillsDir); err != nil {
		slog.Warn("初始化内置技能 skill-manager 失败", "错误", err)
	}
	cfg := config.LoadConfig(r.configPath)
	if cfg == nil {
		return errors.New("请检查配置文件后重新启动")
	}
	if err := notes.GlobalManager.Load(config.RootDir+"/notes.json", cfg.NotesMaxCount); err != nil {
		slog.Warn("加载全局笔记失败，本次运行停用笔记", "错误", err)
	}
	return nil
}

func shutdown(services *errgroup.Group, tools, summaries *background.Runner) error {
	slog.Info("正在停止服务")
	done := make(chan error, 1)
	go func() {
		// 先取消工具，避免正在等待工具的消息处理器阻塞服务退出。
		executor.GlobalToolTaskManager.Shutdown()
		tools.StopAndWait()
		err := services.Wait()
		summaries.StopAndWait()
		session.GlobalSessionManager.Flush()
		if err := mcp.GlobalMCPManager.Close(); err != nil {
			slog.Warn("关闭 MCP 服务失败", "错误", err)
		}
		if err := memory.Close(); err != nil {
			slog.Warn("关闭长期记忆失败", "错误", err)
		}
		done <- err
	}()
	select {
	case err := <-done:
		slog.Info("服务已停止")
		return err
	case <-time.After(shutdownTimeout):
		return fmt.Errorf("等待服务退出超时（%s）: %w", shutdownTimeout, context.DeadlineExceeded)
	}
}
