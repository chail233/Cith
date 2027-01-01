package executor

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"time"

	"charm.land/fantasy"
)

const (
	approvalTTL         = 2 * time.Minute
	maxPendingApprovals = 20
)

// ApprovalRequest 只携带可在原会话公开的审批信息。
type ApprovalRequest struct {
	TaskID    string
	ExpiresAt time.Time
}

type approvalRequestKey struct{}

func WithApprovalRequest(ctx context.Context, send func(ApprovalRequest) error) context.Context {
	return context.WithValue(ctx, approvalRequestKey{}, send)
}

type ApprovalStatus string

const (
	ApprovalNone      ApprovalStatus = "none"
	ApprovalPending   ApprovalStatus = "pending"
	ApprovalApproved  ApprovalStatus = "approved"
	ApprovalRejected  ApprovalStatus = "rejected"
	ApprovalExpired   ApprovalStatus = "expired"
	ApprovalCancelled ApprovalStatus = "cancelled"
)

type Approval struct {
	Status     ApprovalStatus
	OperatorID string
	Reason     string
	ReviewedAt time.Time
	ExpiresAt  time.Time
}

func newApproval(decision Decision) (Approval, error) {
	switch decision {
	case Allow:
		return Approval{Status: ApprovalNone}, nil
	case Ask:
		return Approval{Status: ApprovalPending}, nil
	default:
		return Approval{}, errors.New("审查未通过，不能创建工具任务")
	}
}

func (m *ToolTaskManager) submitApproval(ctx context.Context, t *ToolTask) fantasy.ToolResponse {
	send, _ := ctx.Value(approvalRequestKey{}).(func(ApprovalRequest) error)
	if send == nil || t.notify == nil {
		return fantasy.NewTextErrorResponse("缺少审批通知或任务回调，工具未执行")
	}
	if err := m.register(t); err != nil {
		return fantasy.NewTextErrorResponse(err.Error())
	}
	req := ApprovalRequest{TaskID: t.task.ID, ExpiresAt: t.approval.ExpiresAt}
	m.mu.RLock()
	if !m.closing {
		m.workers.Go(func() {
			if err := send(req); err != nil && ctx.Err() == nil {
				slog.Warn("发送审批提醒失败，任务仍可通过 #do-pending 查询", "任务", req.TaskID, "错误", err)
			}
		})
	}
	m.mu.RUnlock()
	data, _ := json.Marshal(map[string]string{
		"taskId":  req.TaskID,
		"status":  "waiting_approval",
		"message": "等待管理员审批，处理后会自动通知。请勿重复提交或在会话中展示命令和参数。",
	})
	return fantasy.NewTextResponse(string(data))
}

func (m *ToolTaskManager) ListPending() []ToolTaskSnapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var pending []ToolTaskSnapshot
	now := time.Now()
	for _, t := range m.tasks {
		if t.approval.Status == ApprovalPending && now.Before(t.approval.ExpiresAt) {
			pending = append(pending, t.snapshot())
		}
	}
	slices.SortFunc(pending, func(a, b ToolTaskSnapshot) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return pending
}

func (m *ToolTaskManager) Approve(id, operatorID string) error {
	return m.resolve(id, ApprovalApproved, operatorID, "")
}

func (m *ToolTaskManager) Reject(id, operatorID, reason string) error {
	return m.resolve(id, ApprovalRejected, operatorID, reason)
}

func (m *ToolTaskManager) resolve(id string, status ApprovalStatus, operatorID, reason string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.resolveLocked(id, status, operatorID, reason)
}

func (m *ToolTaskManager) resolveLocked(id string, status ApprovalStatus, operatorID, reason string) error {
	t := m.tasks[id]
	if t == nil {
		return errors.New("任务不存在")
	}
	a := &t.approval
	if a.Status != ApprovalPending {
		if status == ApprovalCancelled {
			t.task.Cancel()
			return nil
		}
		return errors.New("任务已处理或无需审批")
	}
	now := time.Now()
	expired := !now.Before(a.ExpiresAt)
	if expired {
		status, operatorID, reason = ApprovalExpired, "", "审批已过期"
	}
	t.expiry.Stop()
	t.expiry = nil
	a.Status, a.OperatorID, a.Reason, a.ReviewedAt = status, operatorID, reason, now
	if status == ApprovalApproved {
		// 沿用原任务，执行超时从批准时开始计算。
		ctx, cancel := taskContext()
		err := t.task.Start(ctx)
		go m.notifyWhenDone(t, cancel)
		return err
	}
	t.task.Cancel()
	go m.notifyWhenDone(t, nil)
	if expired {
		return errors.New("审批已过期")
	}
	return nil
}
