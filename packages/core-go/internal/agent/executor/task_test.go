package executor

import (
	"context"
	"errors"
	"sync"
	"testing"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/background"
	"github.com/chail233/Cith/packages/core-go/internal/task"
)

func TestToolTaskCapturesCallAndContext(t *testing.T) {
	tc := ToolContext{SessionID: "group:42", UserID: "7", SenderName: "小明", IsAdmin: true}
	ctx, cancel := context.WithCancel(WithToolContext(t.Context(), tc))
	defer cancel()
	tool := fantasy.NewAgentTool("echo", "回显", func(ctx context.Context, _ struct{}, call fantasy.ToolCall) (fantasy.ToolResponse, error) {
		if ToolContextFrom(ctx) != tc || ctx.Err() != nil {
			t.Error("工具应使用独立的执行上下文并保留原发起人身份")
		}
		return fantasy.NewTextResponse(call.Input), nil
	})
	call := fantasy.ToolCall{ID: "call", Name: "echo", Input: "{}"}
	job, err := newToolTask(ctx, tool, call, PolicyTrusted, Allow)
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	call.Input = "已修改"
	if err := job.task.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	result, err := job.task.Wait()
	if err != nil || result.Content != "{}" || job.approval.Status != ApprovalNone {
		t.Fatalf("应执行已放行的原始调用，结果=%v，错误=%v", result, err)
	}
}

func TestToolTaskManager(t *testing.T) {
	m := NewToolTaskManager(background.New(t.Context(), 1))
	tool := fantasy.NewAgentTool("test", "测试", func(context.Context, struct{}, fantasy.ToolCall) (fantasy.ToolResponse, error) {
		t.Error("注册或取消待审批任务时不应执行工具")
		return fantasy.ToolResponse{}, nil
	})
	call := fantasy.ToolCall{ID: "call", Name: "test", Input: "{}"}
	if job, err := newToolTask(t.Context(), tool, call, PolicyShell, Deny); err == nil || job != nil {
		t.Fatal("已拒绝的调用不应创建任务")
	}
	for _, id := range []string{"a", "b"} {
		ctx := WithToolContext(t.Context(), ToolContext{SessionID: id})
		job, err := newToolTask(ctx, tool, call, PolicyRequireApproval, Ask)
		if err != nil {
			t.Fatal(err)
		}
		if err := m.register(job); err != nil {
			t.Fatal(err)
		}
		if m.register(job) == nil {
			t.Fatal("重复注册不应覆盖原任务")
		}
	}
	list := m.List("a")
	if len(list) != 1 || list[0].Context.SessionID != "a" || list[0].Status != task.Pending ||
		list[0].Policy != PolicyRequireApproval || list[0].Approval.Status != ApprovalPending {
		t.Fatalf("会话任务列表异常: %+v", list)
	}
	id := list[0].ID
	list[0].Call.Input = "修改快照"
	if got, ok := m.Get(id); !ok || got.Call != call || got.CreatedAt.IsZero() {
		t.Fatalf("查询应返回独立快照: %+v", got)
	}
	if err := m.Cancel(id); err != nil {
		t.Fatal(err)
	}
	if got, ok := m.Get(id); !ok || got.Status != task.Cancelled || got.Approval.Status != ApprovalCancelled {
		t.Fatalf("取消后不应继续等待审批: %+v", got)
	}
	if _, ok := m.Get("missing"); ok || m.Cancel("missing") == nil {
		t.Fatal("应能区分不存在的任务")
	}
}

func TestCancelRunningToolTask(t *testing.T) {
	m := NewToolTaskManager(background.New(t.Context(), 1))
	started := make(chan struct{})
	tool := fantasy.NewAgentTool("wait", "等待取消", func(ctx context.Context, _ struct{}, _ fantasy.ToolCall) (fantasy.ToolResponse, error) {
		close(started)
		<-ctx.Done()
		return fantasy.ToolResponse{}, ctx.Err()
	})
	ctx := WithToolContext(t.Context(), ToolContext{SessionID: "a"})
	job, err := newToolTask(ctx, tool, fantasy.ToolCall{Name: "wait", Input: "{}"}, PolicyTrusted, Allow)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.register(job); err != nil {
		t.Fatal(err)
	}
	if err := job.task.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	<-started
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if err := m.Cancel(job.task.ID); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			if len(m.List("a")) != 1 {
				t.Error("取消期间应能查询任务")
			}
		})
	}
	wg.Wait()
	if _, err := job.task.Wait(); !errors.Is(err, context.Canceled) {
		t.Fatalf("工具未收到取消信号: %v", err)
	}
	if got, ok := m.Get(job.task.ID); !ok || got.Status != task.Cancelled || got.Approval.Status != ApprovalNone {
		t.Fatalf("运行中任务取消状态异常: %+v", got)
	}
}
