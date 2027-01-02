package agent

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/agent/executor"
	"github.com/chail233/Cith/packages/core-go/internal/background"
	"github.com/chail233/Cith/packages/core-go/internal/event"
	"github.com/chail233/Cith/packages/core-go/internal/session"
)

type testModel struct {
	fantasy.LanguageModel
	stream func(fantasy.Call) fantasy.StreamResponse
}

func (m testModel) Stream(_ context.Context, call fantasy.Call) (fantasy.StreamResponse, error) {
	return m.stream(call), nil
}

type testAdapter struct {
	adapter.Adapter
	failFirst bool
	attempts  int
}

func (a *testAdapter) Capabilities() fantasy.ToolInfo {
	return adapter.ReplyCapabilities(adapter.TextCap())
}

func (a *testAdapter) SendReply(space adapter.Space, msg []adapter.MessageSegment) error {
	a.attempts++
	if space.ID != "42" || len(msg) != 1 || msg[0].Data["text"] != "你好" {
		return errors.New("回复目标或消息内容错误")
	}
	if a.failFirst && a.attempts == 1 {
		return errors.New("模拟首次发送失败")
	}
	return nil
}

type countingAgent struct {
	fantasy.Agent
	streams int
	callers []executor.ToolContext
}

func (a *countingAgent) Stream(ctx context.Context, call fantasy.AgentStreamCall) (*fantasy.AgentResult, error) {
	a.streams++
	a.callers = append(a.callers, executor.ToolContextFrom(ctx))
	if a.streams > 2 {
		return nil, errors.New("超出预期的 Stream 次数")
	}
	return a.Agent.Stream(ctx, call)
}

func userEvent(text string, needReply bool) event.Event {
	return event.Event{
		Type:      event.UserMessage,
		Message:   fantasy.NewUserMessage(text),
		Wake:      needReply,
		NeedReply: needReply,
	}
}

func TestDispatch(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, tc := range []struct {
		name         string
		incoming     string
		mention      bool
		failFirst    bool
		textFirst    bool
		wantForced   []bool
		wantStreams  int
		wantAttempts int
	}{
		{name: "收尾时收到追问", incoming: "追问", mention: true, wantForced: []bool{true, false, true, false}, wantStreams: 2, wantAttempts: 2},
		{name: "普通消息只记录", incoming: "闲聊", wantForced: []bool{true, false}, wantStreams: 1, wantAttempts: 1},
		{name: "发送失败后再次调用", failFirst: true, wantForced: []bool{true, true, false}, wantStreams: 1, wantAttempts: 2},
		{name: "仅返回正文后校正并发送", textFirst: true, wantForced: []bool{true, true, false}, wantStreams: 2, wantAttempts: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &testAdapter{failFirst: tc.failFirst}
			s := session.NewSession(adapter.Space{Channel: "onebot", From: "group", ID: "42"}, a)
			s.MsgCountWithoutReply.Store(20)

			requests := 0
			model := testModel{stream: func(call fantasy.Call) fantasy.StreamResponse {
				requests++
				if requests > len(tc.wantForced) {
					t.Fatal("模型请求次数超出预期")
				}
				forced := tc.wantForced[requests-1]
				choice := fantasy.ToolChoiceRequired
				if forced {
					choice = fantasy.SpecificToolChoice("send_message")
				}
				if call.ToolChoice == nil || *call.ToolChoice != choice {
					t.Fatalf("第 %d 次请求应指定 %s", requests, choice)
				}
				if requests == 1 && s.MsgCountWithoutReply.Load() != 0 {
					t.Fatal("进入 Run 时应清零消息计数")
				}
				// 在模型收尾时插入新消息，验证是否需要再启动一次 Stream。
				if requests == 2 && tc.incoming != "" {
					s.MsgCountWithoutReply.Add(1)
					if result, err := Dispatch(t.Context(), s, userEvent(tc.incoming, tc.mention)); err != nil || result != nil {
						t.Fatalf("同一会话只应排队，结果=%v，错误=%v", result, err)
					}
				}
				if requests == 3 && tc.mention {
					checkLastUserMessage(t, call.Prompt, tc.incoming)
				}
				if tc.textFirst && requests == 2 {
					last := call.Prompt[len(call.Prompt)-1]
					text, ok := last.Content[0].(fantasy.TextPart)
					if last.Role != fantasy.MessageRoleUser || !ok || !strings.Contains(text.Text, "send_message") {
						t.Fatal("续跑时应提示模型调用 send_message")
					}
				}
				if tc.textFirst && requests == 1 {
					return slices.Values([]fantasy.StreamPart{
						{Type: fantasy.StreamPartTypeTextStart, ID: "text"},
						{Type: fantasy.StreamPartTypeTextDelta, ID: "text", Delta: "正文"},
						{Type: fantasy.StreamPartTypeTextEnd, ID: "text"},
						{Type: fantasy.StreamPartTypeFinish, FinishReason: fantasy.FinishReasonStop},
					})
				}
				name, input := "finish_turn", "{}"
				if forced {
					name, input = "send_message", `{"segments":[{"type":"text","data":{"text":"你好"}}]}`
				}
				return slices.Values([]fantasy.StreamPart{
					{Type: fantasy.StreamPartTypeToolCall, ID: strconv.Itoa(requests), ToolCallName: name, ToolCallInput: input},
					{Type: fantasy.StreamPartTypeFinish, FinishReason: fantasy.FinishReasonToolCalls},
				})
			}}
			ag := &countingAgent{Agent: fantasy.NewAgent(model)}
			s.Agent = ag
			result, err := Dispatch(t.Context(), s, userEvent("开始", true))
			if err != nil || result == nil || s.NeedReply {
				t.Fatalf("回复未完成，NeedReply=%t，错误=%v", s.NeedReply, err)
			}
			results := result.Steps[len(result.Steps)-1].Content.ToolResults()
			if len(results) != 1 || results[0].ToolName != "finish_turn" || !results[0].StopTurn {
				t.Fatal("最后一步应由 finish_turn 结束 Stream")
			}
			if tc.textFirst {
				for _, msg := range s.GetMessage()[1:] {
					if msg.Role == fantasy.MessageRoleUser {
						t.Fatal("校正提示不应写入会话历史")
					}
				}
			}
			if s.Running || ag.streams != tc.wantStreams || requests != len(tc.wantForced) || a.attempts != tc.wantAttempts {
				t.Fatalf("Running=%t，Stream 次数=%d，模型请求=%d，发送次数=%d", s.Running, ag.streams, requests, a.attempts)
			}
			if tc.incoming != "" && s.MsgCountWithoutReply.Load() != 1 {
				t.Fatal("Run 期间收到的消息应保留计数")
			}
			if tc.incoming != "" && !tc.mention {
				checkLastUserMessage(t, s.GetMessage(), tc.incoming)
			}
		})
	}
}

func TestDispatchCallerIdentity(t *testing.T) {
	t.Chdir(t.TempDir())
	s := session.NewSession(adapter.Space{ID: "42"}, &testAdapter{})
	ag := &countingAgent{Agent: fantasy.NewAgent(testModel{stream: func(call fantasy.Call) fantasy.StreamResponse {
		if call.ToolChoice == nil || *call.ToolChoice != fantasy.ToolChoiceRequired {
			t.Fatal("单独唤醒不应强制发言")
		}
		return slices.Values([]fantasy.StreamPart{
			{Type: fantasy.StreamPartTypeToolCall, ID: "finish", ToolCallName: "finish_turn", ToolCallInput: "{}"},
			{Type: fantasy.StreamPartTypeFinish, FinishReason: fantasy.FinishReasonToolCalls},
		})
	}})}
	s.Agent = ag
	admin := event.Event{
		Type: event.UserMessage, Message: fantasy.NewUserMessage("开始"), Wake: true,
		UserID: "7", SenderName: "小明", IsAdmin: true,
	}
	done := event.Event{Type: event.ToolCompleted, Message: fantasy.NewUserMessage("任务完成"), Wake: true}
	for _, e := range []event.Event{admin, done} {
		if _, err := Dispatch(t.Context(), s, e); err != nil {
			t.Fatal(err)
		}
	}
	want := []executor.ToolContext{
		{SessionID: s.ID, UserID: "7", SenderName: "小明", IsAdmin: true},
		{SessionID: s.ID},
	}
	if !slices.Equal(ag.callers, want) {
		t.Fatalf("后台唤醒不应继承上轮身份，实际为 %+v", ag.callers)
	}
}

func checkLastUserMessage(t *testing.T, messages []fantasy.Message, want string) {
	t.Helper()
	if len(messages) == 0 {
		t.Fatal("缺少消息")
	}
	last := messages[len(messages)-1]
	if last.Role != fantasy.MessageRoleUser || len(last.Content) == 0 {
		t.Fatal("最后一条应为用户消息")
	}
	if text, ok := last.Content[0].(fantasy.TextPart); !ok || text.Text != want {
		t.Fatalf("未收到用户消息 %q", want)
	}
}

type agentWithTool struct {
	fantasy.Agent
	tool fantasy.AgentTool
}

func (a agentWithTool) Stream(ctx context.Context, call fantasy.AgentStreamCall) (*fantasy.AgentResult, error) {
	prepare := call.PrepareStep
	call.PrepareStep = func(ctx context.Context, opts fantasy.PrepareStepFunctionOptions) (context.Context, fantasy.PrepareStepResult, error) {
		ctx, step, err := prepare(ctx, opts)
		step.Tools = append(step.Tools, a.tool)
		return ctx, step, err
	}
	return a.Agent.Stream(ctx, call)
}

func setupToolManager(t *testing.T) {
	t.Helper()
	old := executor.GlobalToolTaskManager
	executor.GlobalToolTaskManager = executor.NewToolTaskManager(background.New(t.Context(), 2))
	t.Cleanup(func() {
		executor.GlobalToolTaskManager.Shutdown()
		executor.GlobalToolTaskManager = old
	})
}

func TestDispatchBackgroundTool(t *testing.T) {
	t.Chdir(t.TempDir())
	synctest.Test(t, func(t *testing.T) {
		setupToolManager(t)
		s := session.NewSession(adapter.Space{ID: "42"}, &testAdapter{})
		done := make(chan struct{})
		tool := fantasy.NewAgentTool("work", "后台任务", func(context.Context, struct{}, fantasy.ToolCall) (fantasy.ToolResponse, error) {
			s.ReceiveEvent(userEvent("追问", true))
			<-done
			return fantasy.NewTextResponse("后台任务结果"), nil
		})
		requests := 0
		model := testModel{stream: func(call fantasy.Call) fantasy.StreamResponse {
			requests++
			var parts []fantasy.StreamPart
			switch requests {
			case 1:
				return slices.Values([]fantasy.StreamPart{
					{Type: fantasy.StreamPartTypeToolCall, ID: "job", ToolCallName: "work", ToolCallInput: "{}"},
					{Type: fantasy.StreamPartTypeFinish, FinishReason: fantasy.FinishReasonToolCalls},
				})
			case 2:
				parts = append(parts, fantasy.StreamPart{Type: fantasy.StreamPartTypeToolCall, ID: "reply", ToolCallName: "send_message", ToolCallInput: `{"segments":[]}`})
			default:
				last := call.Prompt[len(call.Prompt)-1]
				text, ok := last.Content[0].(fantasy.TextPart)
				if last.Role != fantasy.MessageRoleUser || !ok || !strings.Contains(text.Text, "后台任务结果") || !strings.Contains(text.Text, "tool_completed") {
					t.Errorf("新一轮缺少任务完成事件: %+v", last)
				}
			}
			return slices.Values(append(parts,
				fantasy.StreamPart{Type: fantasy.StreamPartTypeToolCall, ID: strconv.Itoa(requests), ToolCallName: "finish_turn", ToolCallInput: "{}"},
				fantasy.StreamPart{Type: fantasy.StreamPartTypeFinish, FinishReason: fantasy.FinishReasonToolCalls},
			))
		}}
		ag := &countingAgent{Agent: agentWithTool{fantasy.NewAgent(model), executor.Wrap(tool, executor.PolicyTrusted, executor.ModeAuto)}}
		s.Agent = ag
		ctx, cancel := context.WithCancel(t.Context())
		_, err := Dispatch(ctx, s, event.Event{Type: event.UserMessage, Message: fantasy.NewUserMessage("执行"), Wake: true, IsAdmin: true})
		cancel()
		if err != nil || s.Running || requests != 2 {
			t.Fatalf("原轮次应在任务完成前结束: %v", err)
		}
		close(done)
		synctest.Wait()
		if requests != 3 || s.Running || s.NeedReply || len(ag.callers) != 2 || ag.callers[1] != (executor.ToolContext{SessionID: s.ID}) {
			t.Fatalf("结果应独立唤醒原会话一次，调用者为 %+v", ag.callers)
		}
		receipts := 0
		for _, message := range s.GetMessage() {
			for _, part := range message.Content {
				if result, ok := fantasy.AsMessagePart[fantasy.ToolResultPart](part); ok && result.ToolCallID == "job" {
					receipts++
				}
			}
		}
		if receipts != 1 {
			t.Fatalf("原工具调用只应保留一条回执，实际为 %d", receipts)
		}
	})
}

func TestNeedReplyDetachesAutoTools(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, duringModel := range []bool{false, true} {
		name := "工具等待期间"
		if duringModel {
			name = "模型推理期间"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				setupToolManager(t)
				s := session.NewSession(adapter.Space{ID: "42"}, &testAdapter{})
				modelReady, release := make(chan struct{}), make(chan struct{})
				var started atomic.Int32
				tool := fantasy.NewParallelAgentTool("work", "耗时任务", func(ctx context.Context, _ struct{}, call fantasy.ToolCall) (fantasy.ToolResponse, error) {
					started.Add(1)
					<-release
					if ctx.Err() != nil {
						t.Error("转后台不应取消工具执行")
					}
					return fantasy.NewTextResponse("完成-" + call.ID), nil
				})
				requests := 0
				model := testModel{stream: func(call fantasy.Call) fantasy.StreamResponse {
					requests++
					var parts []fantasy.StreamPart
					switch requests {
					case 1:
						<-modelReady
						for _, id := range []string{"A", "B"} {
							parts = append(parts, fantasy.StreamPart{Type: fantasy.StreamPartTypeToolCall, ID: id, ToolCallName: "work", ToolCallInput: "{}"})
						}
					case 2:
						if call.ToolChoice == nil || *call.ToolChoice != fantasy.SpecificToolChoice("send_message") {
							t.Error("追问应在下一步触发回复")
						}
						parts = append(parts, fantasy.StreamPart{Type: fantasy.StreamPartTypeToolCall, ID: "reply", ToolCallName: "send_message", ToolCallInput: `{"segments":[]}`})
					default:
						parts = append(parts, fantasy.StreamPart{Type: fantasy.StreamPartTypeToolCall, ID: strconv.Itoa(requests), ToolCallName: "finish_turn", ToolCallInput: "{}"})
					}
					return slices.Values(append(parts, fantasy.StreamPart{Type: fantasy.StreamPartTypeFinish, FinishReason: fantasy.FinishReasonToolCalls}))
				}}
				s.Agent = agentWithTool{fantasy.NewAgent(model), executor.Wrap(tool, executor.PolicyTrusted, executor.ModeAuto)}
				go func() {
					if _, err := Dispatch(t.Context(), s, event.Event{Type: event.Scheduled, Message: fantasy.NewUserMessage("开始"), Wake: true}); err != nil {
						t.Error(err)
					}
				}()
				if !duringModel {
					close(modelReady)
				}
				synctest.Wait()
				if !duringModel && started.Load() != 2 {
					t.Error("两个工具应已并行启动")
				}
				s.ReceiveEvent(event.Event{Type: event.Scheduled, Message: fantasy.NewUserMessage("提醒"), Wake: true})
				synctest.Wait()
				if requests != 1 {
					t.Error("仅唤醒的事件不应打断工具等待")
				}
				s.ReceiveEvent(userEvent("追问", true))
				s.ReceiveEvent(userEvent("再追问", true))
				if duringModel {
					close(modelReady)
				}
				synctest.Wait()
				if started.Load() != 2 || requests != 3 || s.Running || s.NeedReply {
					t.Errorf("工具完成前应已处理追问，启动数=%d，请求数=%d", started.Load(), requests)
				}
				close(release)
				synctest.Wait()
				var results []string
				for _, msg := range s.GetMessage() {
					if msg.Role == fantasy.MessageRoleUser {
						text := msg.Content[0].(fantasy.TextPart).Text
						if strings.Contains(text, "tool_completed") {
							results = append(results, text)
						}
					}
				}
				if len(results) != 2 || !strings.Contains(strings.Join(results, ""), "完成-A") || !strings.Contains(strings.Join(results, ""), "完成-B") {
					t.Errorf("应收到两个独立的后台结果，实际为 %v", results)
				}
			})
		})
	}
}
