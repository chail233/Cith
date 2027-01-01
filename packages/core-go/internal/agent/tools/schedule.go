package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/agent/executor"
	"github.com/chail233/Cith/packages/core-go/internal/scheduler"
)

type scheduleInput struct {
	Action   string        `json:"action" description:"create 创建并启用，list 列出，get 查询，update 修改，delete 删除"`
	ID       string        `json:"id,omitempty" description:"get、update、delete 必填，使用查询返回的任务 ID"`
	Title    *string       `json:"title,omitempty" description:"简短标题"`
	Prompt   *string       `json:"prompt,omitempty" description:"到期后需要做什么、是否需要发言"`
	Schedule *scheduleRule `json:"schedule,omitempty" description:"创建时必填，更新时提供完整新规则，省略则保留原规则"`
	Enabled  *bool         `json:"enabled,omitempty" description:"update 时用 false 暂停、true 恢复"`
}

type scheduleRule struct {
	Kind         scheduler.ScheduleKind `json:"kind" description:"once、every、daily 或 cron"`
	At           string                 `json:"at,omitempty" description:"once 使用本地时间 YYYY-MM-DD HH:mm[:ss] 或带时区的 RFC3339"`
	EveryMinutes int                    `json:"everyMinutes,omitempty" description:"every 的间隔分钟数，至少 1"`
	Times        []string               `json:"times,omitempty" description:"daily 的每日时间列表，格式 HH:mm"`
	Expr         string                 `json:"expr,omitempty" description:"cron 的五段表达式，分 时 日 月 周"`
}

func (r scheduleRule) parse() (scheduler.Schedule, error) {
	rule := scheduler.Schedule{Kind: r.Kind}
	switch r.Kind {
	case scheduler.Once:
		for _, layout := range []string{time.DateTime, "2006-01-02 15:04", time.RFC3339} {
			at, err := time.ParseInLocation(layout, strings.TrimSpace(r.At), time.Local)
			if err == nil {
				rule.At = at
				return rule, nil
			}
		}
		return rule, errors.New("once 需要有效的 at 时间，例如 2027-01-01 09:00")
	case scheduler.Every:
		rule.EveryMinutes = r.EveryMinutes
	case scheduler.Daily:
		rule.Times = r.Times
	case scheduler.Cron:
		rule.Expr = r.Expr
	default:
		return rule, errors.New("kind 必须是 once、every、daily 或 cron")
	}
	return rule, nil
}

func NewScheduleTool(space adapter.Space) fantasy.AgentTool {
	return fantasy.NewAgentTool("schedule",
		"管理当前会话的定时唤醒。到期时会收到 type 为 scheduled 的事件，按其中的 prompt 执行，需要提醒时调用 send_message，不要重复创建任务。",
		func(ctx context.Context, input scheduleInput, _ fantasy.ToolCall) (fantasy.ToolResponse, error) {
			result, err := input.run(space, executor.ToolContextFrom(ctx))
			if err != nil {
				return fantasy.NewTextErrorResponse(err.Error()), nil
			}
			data, err := json.Marshal(result)
			if err != nil {
				return fantasy.ToolResponse{}, err
			}
			return fantasy.NewTextResponse(string(data)), nil
		})
}

func (in scheduleInput) run(space adapter.Space, caller executor.ToolContext) (any, error) {
	if caller.UserID == "" {
		return nil, errors.New("缺少定时任务调用者身份")
	}
	mgr := scheduler.GlobalScheduler
	allowed := func(j scheduler.Job) bool {
		return j.Space == space && (caller.IsAdmin || j.CreatorID == caller.UserID)
	}
	var job scheduler.Job
	switch in.Action {
	case "list":
		items := []scheduler.Job{}
		for _, j := range mgr.List(space) {
			if allowed(j) {
				items = append(items, j)
			}
		}
		return items, nil
	case "create":
		if in.Schedule == nil {
			return nil, errors.New("创建任务需要 schedule")
		}
		job = scheduler.Job{Space: space, CreatorID: caller.UserID}
	case "get", "update", "delete":
		var ok bool
		job, ok = mgr.Get(in.ID)
		if !ok || !allowed(job) {
			return nil, errors.New("当前会话中没有可管理的该任务，请用 list 核对 ID")
		}
		if in.Action == "get" {
			return job, nil
		}
		if in.Action == "delete" {
			return map[string]string{"deleted": job.ID}, mgr.Delete(job.ID)
		}
		if in.Enabled != nil {
			job.Enabled = *in.Enabled
		}
	default:
		return nil, errors.New("action 必须是 create、list、get、update 或 delete")
	}
	if in.Title != nil {
		job.Title = strings.TrimSpace(*in.Title)
	}
	if in.Prompt != nil {
		job.Prompt = strings.TrimSpace(*in.Prompt)
	}
	if in.Schedule != nil {
		rule, err := in.Schedule.parse()
		if err != nil {
			return nil, err
		}
		job.Schedule = rule
	}
	if in.Action == "create" {
		return mgr.Create(job)
	}
	if err := mgr.Update(job); err != nil {
		return nil, err
	}
	updated, ok := mgr.Get(job.ID)
	if !ok {
		return nil, errors.New("任务已被删除")
	}
	return updated, nil
}
