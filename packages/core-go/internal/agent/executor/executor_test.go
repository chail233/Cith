package executor

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/event"
	"github.com/chail233/Cith/packages/core-go/internal/task"
)

func TestImmediateToolResult(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := WithTaskNotify(t.Context(), func(event.Event) { t.Error("同步结果不应重复通知") })
		tool := fantasy.NewAgentTool("test", "测试", func(context.Context, struct{}, fantasy.ToolCall) (fantasy.ToolResponse, error) {
			return fantasy.ToolResponse{Content: "已完成", StopTurn: true}, nil
		})
		for _, mode := range []ExecutionMode{ModeSync, ModeAuto} {
			got, err := Wrap(tool, PolicyTrusted, mode).Run(ctx, fantasy.ToolCall{Input: "{}"})
			if err != nil || got.Content != "已完成" || !got.StopTurn {
				t.Fatalf("应直接返回原始回执，实际为 %+v, %v", got, err)
			}
		}
	})
}

func TestBackgroundToolResult(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode ExecutionMode
		want task.Status
	}{
		{"自动转后台", ModeAuto, task.Completed},
		{"立即转后台", ModeBackground, task.Completed},
		{"执行失败", ModeBackground, task.Failed},
		{"工具错误", ModeAuto, task.Failed},
		{"取消", ModeBackground, task.Cancelled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				events := make(chan event.Event, 2)
				ctx, cancel := context.WithCancel(WithTaskNotify(t.Context(), func(e event.Event) { events <- e }))
				defer cancel()
				release := make(chan struct{})
				tool := fantasy.NewAgentTool("work", "后台任务", func(ctx context.Context, _ struct{}, _ fantasy.ToolCall) (fantasy.ToolResponse, error) {
					select {
					case <-ctx.Done():
						return fantasy.ToolResponse{}, ctx.Err()
					case <-release:
					}
					switch tc.name {
					case "执行失败":
						return fantasy.ToolResponse{}, errors.New("失败")
					case "工具错误":
						return fantasy.NewTextErrorResponse("失败"), nil
					}
					return fantasy.NewTextResponse("结果"), nil
				})
				start := time.Now()
				call := fantasy.ToolCall{ID: "call-1", Name: "work", Input: "{}"}
				got, err := Wrap(tool, PolicyTrusted, tc.mode).Run(ctx, call)
				var receipt struct{ TaskID, Status string }
				if err != nil || json.Unmarshal([]byte(got.Content), &receipt) != nil || receipt.TaskID == "" || receipt.Status != "running" {
					t.Fatalf("缺少后台任务回执: %+v, %v", got, err)
				}
				if elapsed := time.Since(start); (tc.mode == ModeAuto && elapsed != 2*time.Second) || (tc.mode == ModeBackground && elapsed != 0) {
					t.Fatalf("回执等待时间异常: %v", elapsed)
				}
				cancel()
				synctest.Wait()
				if snap, ok := GlobalToolTaskManager.Get(receipt.TaskID); !ok || snap.Status != task.Running {
					t.Fatal("原上下文结束后后台任务应继续运行")
				}
				if tc.want == task.Cancelled {
					if err := GlobalToolTaskManager.Cancel(receipt.TaskID); err != nil {
						t.Fatal(err)
					}
				} else {
					close(release)
				}
				synctest.Wait()
				if len(events) != 1 {
					t.Fatalf("应只通知一次，实际为 %d", len(events))
				}
				e := <-events
				if e.Type != event.ToolCompleted || !e.Wake || e.NeedReply || e.IsAdmin || e.Message.Role != fantasy.MessageRoleUser {
					t.Fatalf("完成事件异常: %+v", e)
				}
				var payload struct{ TaskID, ToolCallID, Tool, Status, Result, Error string }
				if err := json.Unmarshal([]byte(e.Message.Content[0].(fantasy.TextPart).Text), &payload); err != nil {
					t.Fatal(err)
				}
				if payload.TaskID != receipt.TaskID || payload.ToolCallID != call.ID || payload.Tool != call.Name || payload.Status != string(tc.want) ||
					(tc.want == task.Completed && payload.Result != "结果") || (tc.want != task.Completed && payload.Error == "") {
					t.Fatalf("任务结果异常: %+v", payload)
				}
				if snap, ok := GlobalToolTaskManager.Get(receipt.TaskID); !ok || snap.Status != tc.want {
					t.Fatalf("任务快照与回调不一致: %+v", snap)
				}
				time.Sleep(11 * time.Minute)
				if _, ok := GlobalToolTaskManager.Get(receipt.TaskID); ok {
					t.Fatal("完成的后台任务应定时清理")
				}
			})
		})
	}
}

func TestBackgroundRequiresApprovalAndCallback(t *testing.T) {
	tool := fantasy.NewAgentTool("test", "测试", func(context.Context, struct{}, fantasy.ToolCall) (fantasy.ToolResponse, error) {
		t.Error("未放行或缺少回调时不应启动后台任务")
		return fantasy.ToolResponse{}, nil
	})
	ctx := WithTaskNotify(t.Context(), func(event.Event) { t.Error("未执行的任务不应通知") })
	for _, policy := range []Policy{PolicyRequireApproval, PolicyShell} {
		result, err := Execute(ctx, tool, fantasy.ToolCall{Input: "{}"}, policy, ModeBackground)
		if err != nil || !result.IsError {
			t.Fatalf("审批或拒绝分支应保留原行为: %+v, %v", result, err)
		}
	}
	if result, err := Execute(t.Context(), tool, fantasy.ToolCall{Input: "{}"}, PolicyTrusted, ModeBackground); err == nil && !result.IsError {
		t.Fatal("缺少通知函数时不应接受后台任务")
	}
	job, err := newToolTask(ctx, tool, fantasy.ToolCall{Input: "{}"}, PolicyRequireApproval, Ask)
	if err != nil {
		t.Fatal(err)
	}
	var manager ToolTaskManager
	if _, err := manager.execute(job, ModeBackground); err == nil || job.task.Status() != task.Pending {
		t.Fatal("执行器不能直接启动待审批任务")
	}
}
