package executor

import (
	"context"

	"charm.land/fantasy"
)

type managedTool struct {
	fantasy.AgentTool
	policy Policy
}

// Wrap 为工具绑定审查策略，保留原有的工具定义和并行设置。
func Wrap(tool fantasy.AgentTool, policy Policy) fantasy.AgentTool {
	return managedTool{AgentTool: tool, policy: policy}
}

func (t managedTool) Run(ctx context.Context, call fantasy.ToolCall) (fantasy.ToolResponse, error) {
	return Execute(ctx, t.AgentTool, call, t.policy)
}

// Execute 统一审查并执行工具。
func Execute(ctx context.Context, tool fantasy.AgentTool, call fantasy.ToolCall, policy Policy) (fantasy.ToolResponse, error) {
	switch review(ctx, call, policy) {
	case Allow:
		return tool.Run(ctx, call)
	case Ask:
		// TODO: 接入人工审批。
		return fantasy.NewTextErrorResponse("工具调用需要人工审批，暂未执行"), nil
	default:
		return fantasy.NewTextErrorResponse("工具调用已被拒绝"), nil
	}
}
