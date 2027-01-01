package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/agent/executor"
	"github.com/chail233/Cith/packages/core-go/internal/scheduler"
)

func TestScheduleTool(t *testing.T) {
	t.Chdir(t.TempDir())
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if err := scheduler.GlobalScheduler.Start(ctx, func(context.Context, scheduler.Job) error { return nil }); err != nil {
		t.Fatal(err)
	}
	space := adapter.Space{Channel: "onebot", From: "group", ID: "123"}
	tool := NewScheduleTool(space)
	owner := executor.ToolContext{UserID: "42"}
	call := func(tool fantasy.AgentTool, tc executor.ToolContext, input string, wantErr bool) string {
		t.Helper()
		res, err := tool.Run(executor.WithToolContext(ctx, tc), fantasy.ToolCall{Name: "schedule", Input: input})
		if err != nil || res.IsError != wantErr {
			t.Fatalf("输入 %s 返回 %+v, %v", input, res, err)
		}
		return res.Content
	}
	for _, input := range []string{
		`{"action":"create","prompt":"提醒"}`,
		`{"action":"create","prompt":"提醒","schedule":{"kind":"once","at":"时间错误"}}`,
		`{"action":"create","prompt":"提醒","schedule":{"kind":"every","everyMinutes":0}}`,
		`{"action":"delete"}`,
	} {
		call(tool, owner, input, true)
	}
	at := time.Now().Add(time.Hour).Format("2006-01-02 15:04")
	raw := call(tool, owner, fmt.Sprintf(`{"action":"create","title":"提醒","prompt":"喝水","schedule":{"kind":"once","at":%q}}`, at), false)
	var job scheduler.Job
	if err := json.Unmarshal([]byte(raw), &job); err != nil || job.ID == "" || job.Space != space || job.CreatorID != "42" || job.NextRun.Local().Format("2006-01-02 15:04") != at {
		t.Fatalf("创建任务回执错误 %s, %v", raw, err)
	}
	id := job.ID
	other := space
	other.ConversationID = "other"
	get := fmt.Sprintf(`{"action":"get","id":%q}`, id)
	call(tool, owner, get, false)
	call(NewScheduleTool(other), executor.ToolContext{UserID: "43", IsAdmin: true}, get, true)
	if got := call(tool, executor.ToolContext{UserID: "43"}, `{"action":"list"}`, false); got != "[]" {
		t.Fatal("普通成员不应看到其他人的定时任务")
	}
	update := fmt.Sprintf(`{"action":"update","id":%q,"prompt":"喝茶","schedule":{"kind":"daily","times":["10:30"]},"enabled":false}`, id)
	del := fmt.Sprintf(`{"action":"delete","id":%q}`, id)
	call(NewScheduleTool(other), owner, del, true)
	call(tool, executor.ToolContext{UserID: "43"}, update, true)
	call(tool, owner, update, false)
	var list []scheduler.Job
	raw = call(tool, owner, `{"action":"list"}`, false)
	if err := json.Unmarshal([]byte(raw), &list); err != nil || len(list) != 1 || list[0].Enabled || list[0].Title != "提醒" || list[0].Prompt != "喝茶" || list[0].Schedule.Kind != scheduler.Daily {
		t.Fatalf("修改后的任务不正确 %s, %v", raw, err)
	}
	call(tool, owner, fmt.Sprintf(`{"action":"update","id":%q,"enabled":true}`, id), false)
	if j, _ := scheduler.GlobalScheduler.Get(id); !j.Enabled || j.NextRun.IsZero() {
		t.Fatal("重新启用任务失败")
	}
	call(tool, executor.ToolContext{UserID: "43", IsAdmin: true}, del, false)
	if _, ok := scheduler.GlobalScheduler.Get(id); ok {
		t.Fatal("任务未删除")
	}
	call(tool, owner, get, true)
}
