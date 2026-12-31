package tools

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/memory"
)

type getMemoryInput struct {
	Queries []memory.QueryInput `json:"queries" description:"1 到 5 组查询。每组至少填 subject（主语）或 object（宾语），可选 relation（关系），最多填两个字段。"`
}

func NewGetMemoryTool() fantasy.AgentTool {
	return fantasy.NewParallelAgentTool("get_memory",
		"按主语 → 关系 → 宾语查询长期记忆。例如查小林喜欢什么用 {\"subject\":\"小林\",\"relation\":\"喜欢\"}。助手自己的实体名固定为「我」，用户说「我」时用发言人的姓名或账号查询。",
		func(ctx context.Context, input getMemoryInput, _ fantasy.ToolCall) (fantasy.ToolResponse, error) {
			if len(input.Queries) == 0 || len(input.Queries) > 5 {
				return fantasy.NewTextErrorResponse("queries 需要包含 1 到 5 组查询"), nil
			}
			result, err := memory.Query(ctx, input.Queries)
			if err != nil {
				return fantasy.NewTextErrorResponse("查询长期记忆失败。每组至少填 subject 或 object，不能同时填写三个字段。"), nil
			}
			if len(result.Memories) == 0 {
				return fantasy.NewTextResponse("没有找到匹配的长期记忆。"), nil
			}

			// 多个会话共享记忆库，只返回命中的事实，不带出来源摘要中的其他内容。
			slices.SortStableFunc(result.Memories, func(a, b memory.Memory) int {
				return cmp.Compare(b.Time, a.Time)
			})
			var b strings.Builder
			b.WriteString("长期记忆（括号内为记忆更新时间，仅供参考）：")
			size := utf8.RuneCountInString(b.String())
			for _, fact := range result.Memories {
				line := fmt.Sprintf("\n- %s → %s → %s（%s）", fact.Subject, fact.Relation, fact.Object, time.Unix(fact.Time, 0).Format(time.DateTime))
				size += utf8.RuneCountInString(line)
				if size > 6000 {
					b.WriteString("\n结果过长，请缩小查询范围。")
					break
				}
				b.WriteString(line)
			}
			return fantasy.NewTextResponse(b.String()), nil
		})
}
