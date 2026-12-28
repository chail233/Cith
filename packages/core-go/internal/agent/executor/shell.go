package executor

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/config"
	"github.com/chail233/agent-command-guard"
)

func reviewShell(ctx context.Context, call fantasy.ToolCall) Decision {
	var input struct {
		Command string `json:"command"`
		Cwd     string `json:"cwd"`
	}
	if err := json.Unmarshal([]byte(call.Input), &input); err != nil ||
		strings.TrimSpace(input.Command) == "" || strings.ContainsRune(input.Command, 0) {
		return Deny
	}
	cwd, ok := shellWorkingDir(input.Cwd)
	if !ok {
		return Deny
	}
	if cfg := config.Get(); cfg != nil && cfg.ShellGate == "open" && ToolContextFrom(ctx).IsAdmin {
		return Allow
	}

	switch guard.Analyze(input.Command, cwd).Decision {
	case guard.Allow:
		return Allow
	case guard.Block:
		return Deny
	default:
		return Ask
	}
}

// 工作目录相对启动目录解析。审查时允许目录尚未创建，但不创建目录。
func shellWorkingDir(cwd string) (string, bool) {
	if strings.TrimSpace(cwd) == "" {
		cwd = "workspace"
	}
	if !filepath.IsLocal(cwd) {
		return "", false
	}
	root, err := os.OpenRoot(".")
	if err != nil {
		return "", false
	}
	defer root.Close()
	info, err := root.Stat(cwd)
	if err == nil && !info.IsDir() || err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", false
	}
	path, err := filepath.Abs(cwd)
	return path, err == nil
}
