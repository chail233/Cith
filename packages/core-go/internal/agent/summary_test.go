package agent

import (
	"context"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/config"
	"github.com/chail233/Cith/packages/core-go/internal/session"
)

type summaryModel struct {
	testModel
	generate func(fantasy.Call) string
	err      error
}

func (m summaryModel) Generate(_ context.Context, call fantasy.Call) (*fantasy.Response, error) {
	if m.err != nil {
		return nil, m.err
	}
	return &fantasy.Response{
		FinishReason: fantasy.FinishReasonStop,
		Content:      fantasy.ResponseContent{fantasy.TextContent{Text: m.generate(call)}},
	}, nil
}

func TestEmptySummaryDropsOnlySnapshot(t *testing.T) {
	loadAgentConfig(t, config.ProviderConfig{Type: "openai", APIKey: "test-key"})
	synctest.Test(t, func(t *testing.T) {
		s := session.NewSession(adapter.Space{ID: "42"})
		s.Summary = "旧摘要"
		calls := 0
		s.Agent = fantasy.NewAgent(summaryModel{generate: func(fantasy.Call) string {
			calls++
			if calls == 1 {
				s.ReceiveMessage(fantasy.NewUserMessage("总结期间的新消息"), false)
				return "  "
			}
			return "下一轮摘要"
		}})
		s.AppendMessage(fantasy.NewUserMessage("首条消息"), fantasy.NewUserMessage("第二条消息"))
		s.MaybeSummarize()
		synctest.Wait()
		if calls != 0 {
			t.Fatal("未超过阈值时不应请求摘要")
		}
		recent := strings.Repeat("新", config.Get().ChatSummaryThresholdTokens)
		s.AppendMessage(fantasy.NewUserMessage(recent))
		s.MaybeSummarize()
		synctest.Wait()
		messages := s.GetMessage()
		if calls != 1 || s.Summary != "旧摘要" || len(messages) != 2 {
			t.Fatal("空摘要应保留旧摘要，仅丢弃待总结的前缀")
		}
		checkLastUserMessage(t, messages[:1], recent)
		checkLastUserMessage(t, messages, "总结期间的新消息")
		s.MaybeSummarize()
		synctest.Wait()
		if calls != 2 || s.Summary != "下一轮摘要" || len(s.GetMessage()) != 1 {
			t.Fatal("空摘要后仍应能总结后续历史")
		}
	})
}

func TestSummaryTimeoutDropsOnlySnapshot(t *testing.T) {
	loadAgentConfig(t, config.ProviderConfig{Type: "openai", APIKey: "test-key"})
	synctest.Test(t, func(t *testing.T) {
		s := session.NewSession(adapter.Space{ID: "42"})
		s.Summary = "旧摘要"
		s.Agent = fantasy.NewAgent(summaryModel{err: context.DeadlineExceeded})
		s.AppendMessage(fantasy.NewUserMessage(strings.Repeat("旧", config.Get().ChatSummaryThresholdTokens)), fantasy.NewUserMessage("近期消息"))
		s.MaybeSummarize()
		synctest.Wait()
		if s.Summary != "旧摘要" || len(s.GetMessage()) != 1 {
			t.Fatal("超时应保留旧摘要并丢弃待总结的前缀")
		}
		checkLastUserMessage(t, s.GetMessage(), "近期消息")
	})
}

func TestRunBackgroundSummary(t *testing.T) {
	loadAgentConfig(t, config.ProviderConfig{Type: "openai", APIKey: "test-key"})
	synctest.Test(t, func(t *testing.T) {
		s := session.NewSession(adapter.Space{ID: "42"})
		s.Summary = "旧摘要"
		s.AppendMessage(
			fantasy.NewUserMessage(strings.Repeat("旧", config.Get().ChatSummaryThresholdTokens)),
			fantasy.Message{Role: "assistant", Content: []fantasy.MessagePart{fantasy.ToolCallPart{ToolCallID: "1", ToolName: "读取文件", Input: "{}"}}},
			fantasy.Message{Role: "tool", Content: []fantasy.MessagePart{fantasy.ToolResultPart{ToolCallID: "1", Output: fantasy.ToolResultOutputContentText{Text: "读取成功"}}}},
		)
		resume := make(chan struct{})
		calls := 0
		model := summaryModel{generate: func(call fantasy.Call) string {
			calls++
			input := call.Prompt[len(call.Prompt)-1].Content[0].(fantasy.TextPart).Text
			if len(call.Tools) != 0 || !strings.Contains(input, "旧摘要") || !strings.Contains(input, "读取文件") ||
				!strings.Contains(input, "读取成功") || strings.Contains(input, "近期消息") {
				t.Error("摘要应只包含旧摘要和待总结的完整历史，不应注册工具")
			}
			<-resume
			return "新摘要"
		}}
		model.stream = func(fantasy.Call) fantasy.StreamResponse {
			return slices.Values([]fantasy.StreamPart{
				{Type: fantasy.StreamPartTypeToolCall, ID: "2", ToolCallName: "send_message", ToolCallInput: `{"segments":[]}`},
				{Type: fantasy.StreamPartTypeToolCall, ID: "3", ToolCallName: "finish_turn", ToolCallInput: "{}"},
				{Type: fantasy.StreamPartTypeFinish, FinishReason: fantasy.FinishReasonToolCalls},
			})
		}
		s.Agent = fantasy.NewAgent(model)
		turn := Turn{NormalEvent: adapter.NormalEvent{Adapter: &testAdapter{}, Space: s.Space}, Session: s}
		s.ReceiveMessage(fantasy.NewUserMessage("近期消息"), true)
		if _, err := Run(t.Context(), s.Agent, turn); err != nil {
			t.Fatal(err)
		}
		s.MaybeSummarize()
		synctest.Wait()
		if calls != 1 || s.Running || len(s.GetMessage()) != 6 {
			t.Fatal("后台摘要应只启动一次，完成前应保留历史并释放会话")
		}
		if !s.ReceiveMessage(fantasy.NewUserMessage("新追问"), true) {
			t.Fatal("摘要期间应能接收新追问并启动下一轮")
		}
		close(resume)
		synctest.Wait()
		messages, needReply := buildMessages("系统提示", &turn)
		if len(messages) != 6 || !needReply || !strings.Contains(messages[1].Content[0].(fantasy.TextPart).Text, "新摘要") {
			t.Fatal("新摘要应与保留的历史一起交给模型")
		}
		checkLastUserMessage(t, messages[:3], "近期消息")
		checkLastUserMessage(t, messages, "新追问")
	})
}
