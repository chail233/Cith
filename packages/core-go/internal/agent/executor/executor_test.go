package executor

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"testing/synctest"
	"time"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/background"
	"github.com/chail233/Cith/packages/core-go/internal/config"
	"github.com/chail233/Cith/packages/core-go/internal/event"
	"github.com/chail233/Cith/packages/core-go/internal/task"
)

func setupToolManager(t *testing.T) *ToolTaskManager {
	t.Helper()
	old := GlobalToolTaskManager
	m := NewToolTaskManager(background.New(t.Context(), 2))
	GlobalToolTaskManager = m
	t.Cleanup(func() {
		m.Shutdown()
		GlobalToolTaskManager = old
	})
	return m
}

func TestShutdownCancelsTools(t *testing.T) {
	parent, cancel := context.WithCancel(t.Context())
	defer cancel()
	m := NewToolTaskManager(background.New(parent, 1))
	events := make(chan event.Event, 3)
	ctx := WithTaskNotify(t.Context(), func(ctx context.Context, e event.Event) {
		if ctx.Err() == nil {
			t.Error("退出时回执必须携带已取消的服务上下文")
		}
		events <- e
	})
	detach := make(chan struct{})
	close(detach)
	ctx = WithDetachSignal(ctx, detach)
	ctx = WithApprovalRequest(ctx, func(ApprovalRequest) error { return nil })
	started := make(chan struct{})
	tool := fantasy.NewAgentTool("work", "测试", func(ctx context.Context, _ struct{}, _ fantasy.ToolCall) (fantasy.ToolResponse, error) {
		close(started)
		<-ctx.Done()
		return fantasy.ToolResponse{}, ctx.Err()
	})
	call := fantasy.ToolCall{Name: "work", Input: "{}"}
	running, err := newToolTask(ctx, tool, call, PolicyTrusted, Allow)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.execute(running); err != nil {
		t.Fatal(err)
	}
	<-started
	queued, err := newToolTask(ctx, tool, call, PolicyTrusted, Allow)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.execute(queued); err != nil || queued.status() != task.Pending {
		t.Fatalf("执行位置占满时应排队，实际为 %s, %v", queued.status(), err)
	}
	pending, err := newToolTask(ctx, tool, call, PolicyRequireApproval, Ask)
	if err != nil {
		t.Fatal(err)
	}
	if result := m.submitApproval(ctx, pending); result.IsError {
		t.Fatal(result.Content)
	}
	cancel()
	m.Shutdown()
	m.runner.StopAndWait()
	if running.status() != task.Cancelled || queued.status() != task.Cancelled || pending.approval.Status != ApprovalCancelled || len(events) != 3 {
		t.Fatal("退出应等待运行中、排队及待审批任务取消并写回结果")
	}
	if !errors.Is(m.register(running), context.Canceled) {
		t.Fatal("退出后不应接收新任务")
	}
}

func TestQueuedToolDeadline(t *testing.T) {
	t.Chdir(t.TempDir())
	cfg := `{"onebot":{"owner":["42"],"targetUserId":[]},"providers":{"local":{"type":"openai-compatible","baseUrl":"http://localhost"}},"models":{"chat":{"provider":"local","model":"test"}}}`
	if err := os.WriteFile("test.json", []byte(cfg), 0600); err != nil || config.LoadConfig("test.json") == nil {
		t.Fatal("加载配置失败", err)
	}
	synctest.Test(t, func(t *testing.T) {
		m := NewToolTaskManager(background.New(t.Context(), 1))
		release := make(chan struct{})
		if err := m.runner.Go(func(context.Context) { <-release }); err != nil {
			t.Fatal(err)
		}
		tool := fantasy.NewAgentTool("work", "测试", func(context.Context, struct{}, fantasy.ToolCall) (fantasy.ToolResponse, error) {
			t.Error("排队期间已超时的任务不应再执行")
			return fantasy.ToolResponse{}, nil
		})
		ctx := WithTaskNotify(t.Context(), func(context.Context, event.Event) { t.Error("同步超时不应重复通知") })
		job, err := newToolTask(ctx, tool, fantasy.ToolCall{Input: "{}"}, PolicyTrusted, Allow)
		if err != nil {
			t.Fatal(err)
		}
		_, err = m.execute(job)
		close(release)
		synctest.Wait()
		if !errors.Is(err, context.DeadlineExceeded) || job.status() != task.Cancelled {
			t.Fatalf("排队超时应保留超时原因，实际为 %s, %v", job.status(), err)
		}
	})
}

func TestToolCallbackCanRunAnotherTool(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := NewToolTaskManager(background.New(t.Context(), 1))
		release := make(chan struct{})
		tool := fantasy.NewAgentTool("work", "测试", func(_ context.Context, _ struct{}, call fantasy.ToolCall) (fantasy.ToolResponse, error) {
			if call.ID == "first" {
				<-release
			}
			return fantasy.NewTextResponse(call.ID), nil
		})
		job := func(ctx context.Context, id string) *ToolTask {
			t.Helper()
			call := fantasy.ToolCall{ID: id, Name: "work", Input: "{}"}
			task, err := newToolTask(ctx, tool, call, PolicyTrusted, Allow)
			if err != nil {
				t.Fatal(err)
			}
			return task
		}
		second := job(WithTaskNotify(t.Context(), func(context.Context, event.Event) {
			t.Error("同步返回的工具不应重复回调")
		}), "second")
		done := make(chan string, 1)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		ctx = WithTaskNotify(ctx, func(parent context.Context, _ event.Event) {
			if parent.Err() != nil {
				t.Error("原轮次结束不应取消后台回执")
			}
			result, err := m.execute(second)
			if err != nil {
				t.Error(err)
			}
			done <- result.Content
		})
		detach := make(chan struct{})
		close(detach)
		if _, err := m.execute(job(WithDetachSignal(ctx, detach), "first")); err != nil {
			t.Fatal(err)
		}
		cancel()
		close(release)
		if got := <-done; got != "second" {
			t.Fatalf("完成回调未能复用唯一执行位置，得到 %q", got)
		}
		m.Shutdown()
	})
}

func TestImmediateToolResult(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		setupToolManager(t)
		ctx := WithTaskNotify(t.Context(), func(context.Context, event.Event) { t.Error("同步结果不应重复通知") })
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

func TestAutoWaitsForResultWithoutDetach(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		setupToolManager(t)
		ctx := WithDetachSignal(t.Context(), make(chan struct{}))
		ctx = WithTaskNotify(ctx, func(context.Context, event.Event) { t.Error("没有追问时不应转后台") })
		tool := fantasy.NewAgentTool("work", "耗时任务", func(context.Context, struct{}, fantasy.ToolCall) (fantasy.ToolResponse, error) {
			time.Sleep(30 * time.Second)
			return fantasy.NewTextResponse("已完成"), nil
		})
		got, err := Execute(ctx, tool, fantasy.ToolCall{Input: "{}"}, PolicyTrusted, ModeAuto)
		if err != nil || got.Content != "已完成" {
			t.Errorf("没有追问时应等待工具完成，实际为 %+v, %v", got, err)
		}
	})
}

func TestBackgroundToolResult(t *testing.T) {
	for _, tc := range []struct {
		name string
		want task.Status
	}{
		{"完成", task.Completed},
		{"执行失败", task.Failed},
		{"工具错误", task.Failed},
		{"取消", task.Cancelled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				setupToolManager(t)
				events := make(chan event.Event, 2)
				ctx, cancel := context.WithCancel(WithTaskNotify(t.Context(), func(_ context.Context, e event.Event) { events <- e }))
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
				detach := make(chan struct{})
				ctx = WithDetachSignal(ctx, detach)
				close(detach)
				call := fantasy.ToolCall{ID: "call-1", Name: "work", Input: "{}"}
				got, err := Wrap(tool, PolicyTrusted, ModeAuto).Run(ctx, call)
				var receipt struct{ TaskID, Status string }
				if err != nil || json.Unmarshal([]byte(got.Content), &receipt) != nil || receipt.TaskID == "" || receipt.Status != "running" {
					t.Fatalf("缺少后台任务回执: %+v, %v", got, err)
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
	ctx := WithTaskNotify(t.Context(), func(context.Context, event.Event) { t.Error("未执行的任务不应通知") })
	for _, policy := range []Policy{PolicyRequireApproval, PolicyShell} {
		result, err := Execute(ctx, tool, fantasy.ToolCall{Input: "{}"}, policy, ModeAuto)
		if err != nil || !result.IsError {
			t.Fatalf("审批或拒绝分支应保留原行为: %+v, %v", result, err)
		}
	}
	if result, err := Execute(t.Context(), tool, fantasy.ToolCall{Input: "{}"}, PolicyTrusted, ModeAuto); err == nil && !result.IsError {
		t.Fatal("缺少通知函数时不应接受后台任务")
	}
	job, err := newToolTask(ctx, tool, fantasy.ToolCall{Input: "{}"}, PolicyRequireApproval, Ask)
	if err != nil {
		t.Fatal(err)
	}
	var manager ToolTaskManager
	if _, err := manager.execute(job); err == nil || job.task.Status() != task.Pending {
		t.Fatal("执行器不能直接启动待审批任务")
	}
}
