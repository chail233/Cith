package pipeline

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/memory"
)

func handleMemoryGraph(parent context.Context, ctx *Context, _ []string) string {
	dir, err := os.MkdirTemp("", "cith-memory-graph-*")
	if err != nil {
		slog.Error("创建记忆图谱临时目录失败", "错误", err)
		return "创建记忆图谱临时目录失败"
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "memory-graph.html")
	err = memory.ExportHTML(parent, path)
	if errors.Is(err, memory.ErrNotReady) {
		return memory.ErrNotReady.Error()
	}
	if err != nil {
		slog.Error("导出长期记忆图谱失败", "错误", err)
		return "导出记忆图谱失败，请检查服务日志"
	}

	private := adapter.Space{Channel: ctx.Space.Channel, From: "user", ID: ctx.UserID}
	file := adapter.MessageSegment{Type: "file", Data: map[string]any{
		"name":  filepath.Base(path),
		"media": map[string]any{"localPath": path},
	}}
	if err := ctx.Adapter.SendReply(private, []adapter.MessageSegment{file}); err != nil {
		slog.Error("私发记忆图谱失败", "错误", err)
		return "记忆图谱私发失败，请检查私聊连接"
	}
	return ""
}
