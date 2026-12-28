package executor

import (
	"context"

	"charm.land/fantasy"
)

// Policy 由宿主在注册工具时指定，零值要求人工审批。
type Policy uint8

const (
	PolicyRequireApproval Policy = iota
	PolicyTrusted                // 可信内置工具和已安装的 MCP 服务提供的工具
	PolicyShell
)

// Decision 表示本次工具调用的审查结果。
type Decision uint8

const (
	Ask Decision = iota
	Allow
	Deny
)

func review(ctx context.Context, call fantasy.ToolCall, policy Policy) Decision {
	switch policy {
	case PolicyTrusted:
		return Allow
	case PolicyShell:
		return reviewShell(ctx, call)
	default:
		return Ask
	}
}
