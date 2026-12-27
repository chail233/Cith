package agent

import (
	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/agent/executor"
	"github.com/chail233/Cith/packages/core-go/internal/agent/tools"
)

func buildTools(t *Turn) []fantasy.AgentTool {
	return []fantasy.AgentTool{
		executor.Wrap(tools.NewSendMessageTool(t.Adapter, t.Space), executor.PolicyTrusted),
		executor.Wrap(tools.NewFinishTurnTool(), executor.PolicyTrusted),
	}
}
