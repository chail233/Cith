package executor

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/background"
	"github.com/chail233/Cith/packages/core-go/internal/event"
	"github.com/chail233/Cith/packages/core-go/internal/task"
)

func TestApprovalLifecycle(t *testing.T) {
	for _, status := range []ApprovalStatus{ApprovalApproved, ApprovalRejected, ApprovalCancelled, ApprovalExpired} {
		t.Run(string(status), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				m := setupToolManager(t)
				var calls atomic.Int32
				tc := ToolContext{SessionID: "group:42", UserID: "7"}
				call := fantasy.ToolCall{ID: "call-1", Name: "test", Input: `{"command":"secret"}`}
				tool := fantasy.NewAgentTool("test", "测试", func(ctx context.Context, _ struct{}, got fantasy.ToolCall) (fantasy.ToolResponse, error) {
					calls.Add(1)
					if ToolContextFrom(ctx) != tc || got != call || ctx.Err() != nil {
						t.Error("批准后应使用原始参数、身份和新的执行上下文")
					}
					return fantasy.NewTextResponse("已完成"), nil
				})
				events := make(chan event.Event, 2)
				requests := make(chan ApprovalRequest, 1)
				ctx, cancel := context.WithCancel(WithToolContext(t.Context(), tc))
				ctx = WithTaskNotify(ctx, func(_ context.Context, e event.Event) { events <- e })
				ctx = WithApprovalRequest(ctx, func(req ApprovalRequest) error {
					requests <- req
					return nil
				})
				result, err := Execute(ctx, tool, call, PolicyRequireApproval, ModeSync)
				cancel()
				var receipt struct{ TaskID, Status string }
				if err != nil || result.IsError || json.Unmarshal([]byte(result.Content), &receipt) != nil ||
					receipt.Status != "waiting_approval" || strings.Contains(result.Content, "secret") {
					t.Fatalf("待审回执错误: %+v %v", result, err)
				}
				id := receipt.TaskID
				req := <-requests
				if req.TaskID != id || req.ExpiresAt.Sub(time.Now()) != approvalTTL || calls.Load() != 0 {
					t.Fatalf("待审任务不应执行: %+v", req)
				}
				if pending := m.ListPending(); len(pending) != 1 || pending[0].Call != call || pending[0].Status != task.Pending {
					t.Fatalf("待审快照错误: %+v", pending)
				}
				switch status {
				case ApprovalApproved:
					var wg sync.WaitGroup
					var wins atomic.Int32
					for range 16 {
						wg.Go(func() {
							if m.Approve(id, "owner") == nil {
								wins.Add(1)
							}
						})
					}
					wg.Wait()
					if wins.Load() != 1 {
						t.Fatal("只允许一次批准")
					}
				case ApprovalRejected:
					err = m.Reject(id, "owner", "不允许")
				case ApprovalCancelled:
					err = m.Cancel(id)
				case ApprovalExpired:
					time.Sleep(approvalTTL)
				}
				synctest.Wait()
				snap, ok := m.Get(id)
				if err != nil || !ok || snap.Approval.Status != status || len(m.ListPending()) != 0 || len(events) != 1 {
					t.Fatalf("状态流转异常: %+v, %v, 通知次数 %d", snap, err, len(events))
				}
				if m.Approve(id, "other") == nil || m.Reject(id, "other", "") == nil {
					t.Fatal("已处理任务不应重复审批")
				}
				e := <-events
				content := e.Message.Content[0].(fantasy.TextPart).Text
				if !e.Wake || e.NeedReply || e.IsAdmin || !strings.Contains(content, id) || strings.Contains(content, "secret") {
					t.Fatalf("结果事件有误: %+v", e)
				}
				if status == ApprovalApproved {
					if calls.Load() != 1 || e.Type != event.ToolCompleted || snap.Approval.OperatorID != "owner" {
						t.Fatal("批准后应只执行一次并投递完成事件")
					}
				} else if calls.Load() != 0 || e.Type != event.ToolRejected || !strings.Contains(content, string(status)) {
					t.Fatalf("未批准的任务应投递拒绝事件: %s", content)
				}
				time.Sleep(approvalTTL + time.Minute)
				if len(events) != 0 {
					t.Fatal("过期定时器不应重复投递")
				}
			})
		})
	}
}

func TestApprovalQueueLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := NewToolTaskManager(background.New(t.Context(), 1))
		ctx := WithTaskNotify(t.Context(), func(context.Context, event.Event) {})
		for i := 0; i <= maxPendingApprovals; i++ {
			job, err := newToolTask(ctx, nil, fantasy.ToolCall{}, PolicyRequireApproval, Ask)
			if err != nil {
				t.Fatal(err)
			}
			if err := m.register(job); (err != nil) != (i == maxPendingApprovals) {
				t.Fatalf("待审队列上限异常: %v", err)
			}
		}
		time.Sleep(approvalTTL)
		synctest.Wait()
		if len(m.ListPending()) != 0 {
			t.Fatal("过期后应释放审批名额")
		}
	})
}
