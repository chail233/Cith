package executor

import (
	"errors"
	"time"
)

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
