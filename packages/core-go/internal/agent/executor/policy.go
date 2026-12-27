package executor

import "charm.land/fantasy"

// Policy 由宿主在注册工具时指定，零值要求人工审批。
type Policy uint8

const (
	PolicyRequireApproval Policy = iota
	PolicyTrusted
	PolicyShell
	PolicyExternal
)

// Decision 表示本次工具调用的审查结果。
type Decision uint8

const (
	Ask Decision = iota
	Allow
	Deny
)

func review(call fantasy.ToolCall, policy Policy) Decision {
	switch policy {
	case PolicyTrusted:
		return Allow
	case PolicyShell:
		return reviewShell(call)
	case PolicyExternal:
		return reviewExternal(call)
	default:
		return Ask
	}
}

func reviewShell(call fantasy.ToolCall) Decision {
	// TODO: 审查 Shell 命令、参数和工作目录。
	return Ask
}

func reviewExternal(call fantasy.ToolCall) Decision {
	// TODO: 检查外部工具来源和授权记录。
	return Ask
}
