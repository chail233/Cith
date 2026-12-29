package executor

import (
	"context"
	"encoding/json"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/agent/shell"
	"github.com/chail233/Cith/packages/core-go/internal/config"
	"github.com/chail233/agent-command-guard"
)

func reviewShell(ctx context.Context, call fantasy.ToolCall) Decision {
	var input shell.Input
	if err := json.Unmarshal([]byte(call.Input), &input); err != nil {
		return Deny
	}
	cwd, err := input.WorkingDir(false)
	if err != nil {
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
