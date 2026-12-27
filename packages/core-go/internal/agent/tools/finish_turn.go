package tools

import (
	"context"

	"charm.land/fantasy"
)

func NewFinishTurnTool() fantasy.AgentTool {
	return fantasy.NewAgentTool("finish_turn", "任务完成或需要等待用户回复时，结束当前轮次。",
		func(context.Context, struct{}, fantasy.ToolCall) (fantasy.ToolResponse, error) {
			result := fantasy.NewTextResponse("本轮已结束")
			result.StopTurn = true
			return result, nil
		})
}
