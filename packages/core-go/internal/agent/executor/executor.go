package executor

import (
	"context"
	"errors"

	"charm.land/fantasy"
)

type ExecutionMode uint8

const (
	ModeSync       ExecutionMode = iota // 直接等待工具回执
	ModeAuto                            // 短暂等待，超时转入后台
	ModeBackground                      // 立即返回任务 ID
)

type managedTool struct {
	fantasy.AgentTool
	policy Policy
	mode   ExecutionMode
}

// Wrap 为工具绑定审查策略和执行模式，保留原有的工具定义和并行设置。
func Wrap(tool fantasy.AgentTool, policy Policy, mode ExecutionMode) fantasy.AgentTool {
	return managedTool{AgentTool: tool, policy: policy, mode: mode}
}

func (t managedTool) Run(ctx context.Context, call fantasy.ToolCall) (fantasy.ToolResponse, error) {
	return Execute(ctx, t.AgentTool, call, t.policy, t.mode)
}

// Execute 统一审查并执行工具。
func Execute(ctx context.Context, tool fantasy.AgentTool, call fantasy.ToolCall, policy Policy, mode ExecutionMode) (fantasy.ToolResponse, error) {
	decision := review(ctx, call, policy)
	switch decision {
	case Allow:
		if mode == ModeSync {
			return tool.Run(ctx, call)
		}
	case Ask:
		// TODO: 接入人工审批。
		return fantasy.NewTextErrorResponse("工具调用需要人工审批，暂未执行"), nil
	default:
		return fantasy.NewTextErrorResponse("工具调用已被拒绝"), nil
	}
	if mode != ModeAuto && mode != ModeBackground {
		return fantasy.ToolResponse{}, errors.New("未知的工具执行模式")
	}
	if err := ctx.Err(); err != nil {
		return fantasy.ToolResponse{}, err
	}
	t, err := newToolTask(ctx, tool, call, policy, decision)
	if err != nil {
		return fantasy.ToolResponse{}, err
	}
	return GlobalToolTaskManager.execute(t, mode)
}
