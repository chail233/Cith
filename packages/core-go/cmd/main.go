package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/chail233/Cith/packages/core-go/internal/app"
	"github.com/chail233/Cith/packages/core-go/internal/config"
)

func main() {
	configPath := flag.String("config", "", "配置文件路径，默认使用启动目录下的 "+config.DefaultConfigPath)
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := app.NewRuntime(*configPath).Run(ctx); err != nil {
		slog.Error("服务异常退出", "错误", err)
		os.Exit(1)
	}
}
