package pipeline

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/agent/executor"
)

// 白名单外只允许管理员在自己的私聊中处理审批。
func isPrivateApprovalCommand(ctx *Context) bool {
	if !ctx.IsAdmin || ctx.Space.From != "user" || ctx.Space.ID != ctx.UserID {
		return false
	}
	name, _, _ := parseCommand(extractText(ctx.Message))
	return name == "do-pending" || name == "do-yes" || name == "do-no"
}

func handlePending(_ context.Context, ctx *Context, ids []string) string {
	var details []string
	for _, t := range executor.GlobalToolTaskManager.ListPending() {
		if len(ids) > 0 && !slices.Contains(ids, t.ID) {
			continue
		}
		details = append(details, fmt.Sprintf("任务 %s（%s 前有效）\n来源：%s\n发起人：%q（%s）\n工具：%s\n参数：%s",
			t.ID, t.Approval.ExpiresAt.Format("15:04:05"), t.Context.SessionID,
			t.Context.SenderName, t.Context.UserID, t.Call.Name, t.Call.Input))
	}
	if len(details) == 0 {
		return "没有匹配的待审批任务"
	}
	// 无论从哪里查询，含原始参数的消息只投递到管理员本人的私聊。
	private := adapter.Space{Channel: ctx.Space.Channel, From: "user", ID: ctx.UserID}
	text := strings.Join(details, "\n\n")
	err := ctx.Adapter.SendReply(private, []adapter.MessageSegment{{Type: "text", Data: map[string]any{"text": text}}})
	if err != nil {
		slog.Error("发送审批详情失败", "错误", err)
		return "审批详情私发失败，请检查私聊连接"
	}
	return ""
}

func handleApprove(_ context.Context, ctx *Context, ids []string) string {
	return handleApproval(ctx, ids, true)
}

func handleReject(_ context.Context, ctx *Context, ids []string) string {
	return handleApproval(ctx, ids, false)
}

func handleApproval(ctx *Context, ids []string, approve bool) string {
	if len(ids) == 0 {
		return "用法：#do-yes <id...> 或 #do-no <id...>"
	}
	var lines []string
	for _, id := range ids {
		var err error
		action := "已拒绝"
		if approve {
			err = executor.GlobalToolTaskManager.Approve(id, ctx.UserID)
			action = "已批准"
		} else {
			err = executor.GlobalToolTaskManager.Reject(id, ctx.UserID, "管理员拒绝了本次操作")
		}
		if err != nil {
			action = err.Error()
		}
		lines = append(lines, id+" "+action)
	}
	return strings.Join(lines, "\n")
}
