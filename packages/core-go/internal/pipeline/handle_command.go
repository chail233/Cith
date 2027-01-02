package pipeline

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
)

type command struct {
	name        string
	needAdmin   bool
	description string
	params      []param
	handle      func(context.Context, *Context, []string) string
}

type param struct {
	name        string
	description string
}

func commandList() []command {
	return []command{
		{name: "help", description: "显示指令列表", handle: handleHelp},
		{name: "memory-graph", needAdmin: true, description: "导出长期记忆图谱并私发 HTML 文件", handle: handleMemoryGraph},
		{name: "do-pending", needAdmin: true, description: "私聊查看待审批任务，可指定任务 ID", handle: handlePending},
		{name: "do-yes", needAdmin: true, description: "批准工具调用", params: []param{{"id", "任务 ID，多个用空格分隔"}}, handle: handleApprove},
		{name: "do-no", needAdmin: true, description: "拒绝工具调用", params: []param{{"id", "任务 ID，多个用空格分隔"}}, handle: handleReject},
	}
}

func extractText(message []adapter.MessageSegment) string {
	var text strings.Builder
	for _, segment := range message {
		if segment.Type == "text" {
			part, _ := segment.Data["text"].(string)
			text.WriteString(part)
		}
	}
	return text.String()
}

// parseCommand 区分普通消息、缺少指令名的消息和带参数的指令。
func parseCommand(text string) (name string, args []string, hasPrefix bool) {
	body, ok := strings.CutPrefix(strings.TrimSpace(text), "#")
	if !ok {
		return "", nil, false
	}
	parts := strings.Fields(body)
	if len(parts) == 0 || !strings.HasPrefix(body, parts[0]) {
		return "", nil, true
	}
	return parts[0], parts[1:], true
}

func handleCommand(parent context.Context, ctx *Context) {
	name, args, hasPrefix := parseCommand(extractText(ctx.Message))
	if !hasPrefix {
		return
	}
	if name == "" {
		replyCommand(ctx, "指令格式无效，请输入 #help 查看指令列表")
		return
	}

	for _, cmd := range commandList() {
		if cmd.name != name {
			continue
		}
		if cmd.needAdmin && !ctx.IsAdmin {
			replyCommand(ctx, "无权限，该指令仅管理员可用")
			return
		}
		replyCommand(ctx, cmd.handle(parent, ctx, args))
		return
	}
	// 未注册的指令交给后续处理器。
}

func replyCommand(ctx *Context, text string) {
	ctx.Handled = true
	if text == "" {
		return
	}
	message := []adapter.MessageSegment{{Type: "text", Data: map[string]any{"text": text}}}
	if err := ctx.Adapter.SendReply(ctx.Space, message); err != nil {
		slog.Error("发送指令回复失败", "错误", err)
	}
}

func handleHelp(_ context.Context, ctx *Context, _ []string) string {
	var lines []string
	for _, cmd := range commandList() {
		if cmd.needAdmin && !ctx.IsAdmin {
			continue
		}
		var usage strings.Builder
		usage.WriteString("#" + cmd.name)
		for _, p := range cmd.params {
			usage.WriteString(fmt.Sprintf(" <%s:%s>", p.name, p.description))
		}
		lines = append(lines, usage.String()+"  "+cmd.description)
	}
	return strings.Join(lines, "\n")
}
