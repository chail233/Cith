package agent

import (
	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/agent/executor"
	"github.com/chail233/Cith/packages/core-go/internal/agent/tools"
	"github.com/chail233/Cith/packages/core-go/internal/memory"
	"github.com/chail233/Cith/packages/core-go/internal/notes"
	"github.com/chail233/Cith/packages/core-go/internal/session"
)

func buildNotesTool(view notes.Snapshot) fantasy.AgentTool {
	if !view.Enabled() {
		return nil
	}
	return executor.Wrap(tools.NewManageNotesTool(view), executor.PolicyTrusted, executor.ModeSync)
}

func buildTools(s *session.Session) []fantasy.AgentTool {
	list := []fantasy.AgentTool{
		executor.Wrap(tools.NewSendMessageTool(s.Adapter, s.Space), executor.PolicyTrusted, executor.ModeSync),
		executor.Wrap(tools.NewScheduleTool(s.Space), executor.PolicyTrusted, executor.ModeSync),
		executor.Wrap(tools.NewRunShellTool(), executor.PolicyShell, executor.ModeAuto),
		executor.Wrap(tools.NewViewImageTool(s.Space), executor.PolicyTrusted, executor.ModeAuto),
		executor.Wrap(tools.NewSearchTools(), executor.PolicyTrusted, executor.ModeAuto),
		executor.Wrap(tools.NewUseTool(), executor.PolicyTrusted, executor.ModeAuto),
		executor.Wrap(tools.NewFinishTurnTool(), executor.PolicyTrusted, executor.ModeSync),
	}
	if memory.Ready() {
		list = append(list, executor.Wrap(tools.NewGetMemoryTool(), executor.PolicyTrusted, executor.ModeAuto))
	}
	return list
}
