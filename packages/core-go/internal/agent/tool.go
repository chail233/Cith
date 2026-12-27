package agent

import (
	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/agent/tools"
)

func buildTools(t *Turn) []fantasy.AgentTool {
	return []fantasy.AgentTool{
		tools.NewSendMessageTool(t.Adapter, t.Space),
		tools.NewFinishTurnTool(),
	}
}
