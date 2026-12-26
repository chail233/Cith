package agent

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"testing"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/adapter"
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
}

func (a *countingAgent) Stream(ctx context.Context, call fantasy.AgentStreamCall) (*fantasy.AgentResult, error) {
	a.streams++
	if a.streams > 2 {
		return nil, errors.New("超出预期的 Stream 次数")
	}
	return a.Agent.Stream(ctx, call)
}

func TestRun(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, tc := range []struct {
		name         string
		incoming     string
		mention      bool
		failFirst    bool
		textOnly     bool
		wantForced   []bool
		wantStreams  int
		wantAttempts int
	}{
		{name: "收尾时收到追问", incoming: "追问", mention: true, wantForced: []bool{true, false, true, false}, wantStreams: 2, wantAttempts: 2},
		{name: "普通消息只记录", incoming: "闲聊", wantForced: []bool{true, false}, wantStreams: 1, wantAttempts: 1},
		{name: "发送失败后再次调用", failFirst: true, wantForced: []bool{true, true, false}, wantStreams: 1, wantAttempts: 2},
		{name: "仅返回正文时保留回复需求", textOnly: true, wantForced: []bool{true}, wantStreams: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := session.NewSession(adapter.Space{Channel: "onebot", From: "group", ID: "42"})
			a := &testAdapter{failFirst: tc.failFirst}
			turn := Turn{NormalEvent: adapter.NormalEvent{Adapter: a, Space: s.Space}, Session: s}
			s.MsgCountWithoutReply.Store(20)
			if !s.ReceiveMessage(fantasy.NewUserMessage("开始"), true) {
				t.Fatal("首条消息应触发 Run")
			}

			requests := 0
			model := testModel{stream: func(call fantasy.Call) fantasy.StreamResponse {
				requests++
				if requests > len(tc.wantForced) {
					t.Fatal("模型请求次数超出预期")
				}
				forced := tc.wantForced[requests-1]
				choice := fantasy.ToolChoiceAuto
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
					if s.ReceiveMessage(fantasy.NewUserMessage(tc.incoming), tc.mention) {
						t.Fatal("同一会话不应并行启动 Run")
					}
				}
				if requests == 3 && tc.mention {
					checkLastUserMessage(t, call.Prompt, tc.incoming)
				}
				if forced && !tc.textOnly {
					return slices.Values([]fantasy.StreamPart{
						{Type: fantasy.StreamPartTypeToolCall, ID: strconv.Itoa(requests), ToolCallName: "send_message", ToolCallInput: `{"segments":[{"type":"text","data":{"text":"你好"}}]}`},
						{Type: fantasy.StreamPartTypeFinish, FinishReason: fantasy.FinishReasonToolCalls},
					})
				}
				return slices.Values([]fantasy.StreamPart{
					{Type: fantasy.StreamPartTypeTextStart, ID: "text"},
					{Type: fantasy.StreamPartTypeTextDelta, ID: "text", Delta: "正文"},
					{Type: fantasy.StreamPartTypeTextEnd, ID: "text"},
					{Type: fantasy.StreamPartTypeFinish, FinishReason: fantasy.FinishReasonStop},
				})
			}}
			ag := &countingAgent{Agent: fantasy.NewAgent(model)}
			_, err := Run(t.Context(), ag, turn)
			if tc.textOnly {
				// Fantasy 拒绝以 assistant 结尾且 Prompt 为空的续跑请求。
				if err == nil || !s.NeedReply {
					t.Fatal("续跑失败时不能将正文视为已执行 send_message")
				}
				t.Logf("纯文本续跑失败，已保留回复需求: %v", err)
			} else if err != nil || s.NeedReply {
				t.Fatalf("回复未完成，NeedReply=%t，错误=%v", s.NeedReply, err)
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
