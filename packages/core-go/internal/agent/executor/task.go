package executor

import (
	"context"
	"time"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/task"
)

type ToolTask struct {
	task     *task.Task[fantasy.ToolResponse]
	call     fantasy.ToolCall
	context  ToolContext
	policy   Policy
	approval Approval
}

func newToolTask(ctx context.Context, tool fantasy.AgentTool, call fantasy.ToolCall, policy Policy, decision Decision) (*ToolTask, error) {
	approval, err := newApproval(decision)
	if err != nil {
		return nil, err
	}
	tc := ToolContextFrom(ctx)
	return &ToolTask{
		call:     call,
		context:  tc,
		policy:   policy,
		approval: approval,
		task: task.New(func(runCtx context.Context) (fantasy.ToolResponse, error) {
			return tool.Run(WithToolContext(runCtx, tc), call)
		}),
	}, nil
}

// ToolTaskSnapshot 只包含查询所需的信息，不暴露任务的启动和取消能力。
type ToolTaskSnapshot struct {
	ID        string
	CreatedAt time.Time
	Status    task.Status
	Call      fantasy.ToolCall
	Context   ToolContext
	Policy    Policy
	Approval  Approval
}

func (t *ToolTask) snapshot() ToolTaskSnapshot {
	return ToolTaskSnapshot{
		ID:        t.task.ID,
		CreatedAt: t.task.CreatedAt,
		Status:    t.task.Status(),
		Call:      t.call,
		Context:   t.context,
		Policy:    t.policy,
		Approval:  t.approval,
	}
}
