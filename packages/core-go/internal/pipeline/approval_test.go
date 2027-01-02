package pipeline

import (
	"context"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/adapter/onebot"
	"github.com/chail233/Cith/packages/core-go/internal/agent"
	"github.com/chail233/Cith/packages/core-go/internal/agent/executor"
	"github.com/chail233/Cith/packages/core-go/internal/background"
	"github.com/chail233/Cith/packages/core-go/internal/config"
	"github.com/chail233/Cith/packages/core-go/internal/event"
	"github.com/chail233/Cith/packages/core-go/internal/session"
)

type approvalReply struct {
	space adapter.Space
	text  string
}

type approvalAdapter struct {
	adapter.Adapter
	replies chan approvalReply
}

func (a *approvalAdapter) Capabilities() fantasy.ToolInfo {
	return adapter.ReplyCapabilities(adapter.TextCap())
}

func (a *approvalAdapter) SendReply(space adapter.Space, msg []adapter.MessageSegment) error {
	a.replies <- approvalReply{space, extractText(msg)}
	return nil
}

type approvalAgent struct {
	fantasy.Agent
	stream func(context.Context, fantasy.AgentStreamCall)
}

func (a approvalAgent) Stream(ctx context.Context, call fantasy.AgentStreamCall) (*fantasy.AgentResult, error) {
	a.stream(ctx, call)
	return &fantasy.AgentResult{}, nil
}

func TestApprovalCommands(t *testing.T) {
	t.Chdir(t.TempDir())
	data := `{"onebot":{"owner":["1"],"targetGroupId":["42"],"targetUserId":["99"]},
		"providers":{"test":{"type":"openai","apiKey":"test"}},
		"models":{"chat":{"provider":"test","model":"test"}}}`
	if err := os.WriteFile("config.json", []byte(data), 0600); err != nil || config.LoadConfig("config.json") == nil {
		t.Fatalf("加载测试配置失败: %v", err)
	}
	synctest.Test(t, func(t *testing.T) {
		old := executor.GlobalToolTaskManager
		executor.GlobalToolTaskManager = executor.NewToolTaskManager(background.New(t.Context(), 1))
		defer func() {
			executor.GlobalToolTaskManager.Shutdown()
			executor.GlobalToolTaskManager = old
		}()
		group := adapter.Space{Channel: "onebot", From: "group", ID: "42"}
		private := adapter.Space{Channel: "onebot", From: "user", ID: "1"}
		a := &approvalAdapter{Adapter: onebot.NewServer(nil), replies: make(chan approvalReply, 10)}
		s := session.NewSession(group, a)
		var calls atomic.Int32
		tool := fantasy.NewAgentTool("test", "测试", func(context.Context, struct{}, fantasy.ToolCall) (fantasy.ToolResponse, error) {
			calls.Add(1)
			return fantasy.NewTextResponse("完成"), nil
		})
		var results []string
		s.Agent = approvalAgent{stream: func(ctx context.Context, call fantasy.AgentStreamCall) {
			if !executor.ToolContextFrom(ctx).IsAdmin && executor.ToolContextFrom(ctx).UserID == "7" {
				for _, id := range []string{"a", "b", "c"} {
					input := fantasy.ToolCall{ID: id, Name: "test", Input: `{"command":"secret-parameter"}`}
					got, err := executor.Execute(ctx, tool, input, executor.PolicyRequireApproval, executor.ModeAuto)
					if err != nil || got.IsError {
						t.Fatalf("挂起失败: %v %+v", err, got)
					}
				}
				return
			}
			last := call.Messages[len(call.Messages)-1]
			results = append(results, last.Content[0].(fantasy.TextPart).Text)
		}}
		if _, err := agent.Dispatch(t.Context(), s, event.Event{
			Type: event.UserMessage, UserID: "7", Wake: true, Message: fantasy.NewUserMessage("执行"),
		}); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if len(a.replies) != 3 || calls.Load() != 0 || s.Running {
			t.Fatal("应只发审批通知并立即释放会话")
		}
		pending := executor.GlobalToolTaskManager.ListPending()
		if len(pending) != 3 {
			t.Fatalf("待审数量错误: %d", len(pending))
		}
		for range pending {
			r := <-a.replies
			if r.space != group || !strings.Contains(r.text, "#do-pending") || strings.Contains(r.text, "secret") {
				t.Fatalf("应在原群发送不带参数的提醒: %+v", r)
			}
		}
		pipe := NewPipeline()
		send := func(space adapter.Space, userID, text string) {
			pipe.Run(t.Context(), adapter.NormalEvent{Adapter: a, Space: space, UserID: userID,
				Message: []adapter.MessageSegment{{Type: "text", Data: map[string]any{"text": text}}},
			})
		}
		id := pending[0].ID
		for _, cmd := range []string{"#do-pending", "#do-yes " + id, "#do-no " + id} {
			send(group, "7", cmd)
			if r := <-a.replies; !strings.Contains(r.text, "无权限") || strings.Contains(r.text, "secret") {
				t.Fatalf("非管理员访问审批: %+v", r)
			}
		}
		send(private, "1", "#help")
		if len(a.replies) != 0 {
			t.Fatal("白名单例外不应放行普通指令")
		}
		for _, space := range []adapter.Space{group, private} {
			send(space, "1", "#do-pending "+id)
			if r := <-a.replies; r.space != private || !strings.Contains(r.text, "secret-parameter") || !strings.Contains(r.text, id) {
				t.Fatalf("审批详情应仅发给管理员本人: %+v", r)
			}
		}
		send(group, "1", "#do-no "+id)
		synctest.Wait()
		if r := <-a.replies; strings.Contains(r.text, "secret") || len(results) != 1 || !strings.Contains(results[0], "tool_rejected") {
			t.Fatalf("拒绝事件未回到原会话: %+v", results)
		}
		send(private, "1", "#do-yes "+pending[1].ID+" "+pending[2].ID)
		synctest.Wait()
		if calls.Load() != 2 || len(executor.GlobalToolTaskManager.ListPending()) != 0 || s.Running {
			t.Fatal("管理员应能从私聊批量批准，原会话应完成处理")
		}
	})
}
