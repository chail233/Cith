package tools

import (
	"context"
	"fmt"
	"log/slog"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/notes"
)

type manageNotesInput struct {
	Action  string `json:"action" description:"add 新增、update 改写或 delete 删除"`
	ID      string `json:"id,omitempty" description:"修改或删除时填笔记编号，如 n1"`
	Content string `json:"content,omitempty" description:"新增或改写时填完整的单行笔记，用第一人称描述可复用的经验"`
}

// NewManageNotesTool 只供后台摘要使用。
func NewManageNotesTool(view notes.Snapshot) fantasy.AgentTool {
	return fantasy.NewAgentTool("manage_notes",
		fmt.Sprintf("整理我的全局笔记，每次处理一条，每条最多 %d 字。相似的经验合并到已有笔记。", notes.MaxLength),
		func(ctx context.Context, in manageNotesInput, _ fantasy.ToolCall) (fantasy.ToolResponse, error) {
			if err := ctx.Err(); err != nil {
				return fantasy.ToolResponse{}, err
			}
			id, err := view.Apply(in.Action, in.ID, in.Content)
			if err != nil {
				slog.Warn("整理全局笔记失败", "错误", err)
				return fantasy.NewTextErrorResponse("本条笔记未修改，请继续输出会话摘要。"), nil
			}
			return fantasy.NewTextResponse("已处理笔记 " + id + "，请继续输出会话摘要。"), nil
		})
}
