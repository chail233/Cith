package agent

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/background"
	"github.com/chail233/Cith/packages/core-go/internal/config"
	"github.com/chail233/Cith/packages/core-go/internal/session"
)

func summarySession(t *testing.T, a adapter.Adapter) *session.Session {
	t.Helper()
	var manager session.Manager
	if err := manager.Load(t.TempDir(), background.New(t.Context(), 1)); err != nil {
		t.Fatal(err)
	}
	return manager.GetSession(adapter.Space{ID: "42"}, a)
}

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
		s := summarySession(t, nil)
		s.Summary = "旧摘要"
		calls := 0
		s.Agent = fantasy.NewAgent(summaryModel{generate: func(fantasy.Call) string {
			calls++
			if calls == 1 {
				s.ReceiveEvent(userEvent("总结期间的新消息", false))
				return "  "
			}
			return "下一轮摘要"
		}})
		s.AppendMessage(fantasy.NewUserMessage("首条消息"), fantasy.NewUserMessage("第二条消息"))
		s.MaybeSummarize("系统提示", nil)
		synctest.Wait()
		if calls != 0 {
			t.Fatal("未超过阈值时不应请求摘要")
		}
		recent := strings.Repeat("新", config.Get().ChatSummaryThresholdTokens)
		s.AppendMessage(fantasy.NewUserMessage(recent))
		s.MaybeSummarize("系统提示", nil)
		synctest.Wait()
		messages := s.GetMessage()
		if calls != 1 || s.Summary != "旧摘要" || len(messages) != 2 {
			t.Fatal("空摘要应保留旧摘要，仅丢弃待总结的前缀")
		}
		checkLastUserMessage(t, messages[:1], recent)
		checkLastUserMessage(t, messages, "总结期间的新消息")
		s.MaybeSummarize("系统提示", nil)
		synctest.Wait()
		if calls != 2 || s.Summary != "下一轮摘要" || len(s.GetMessage()) != 1 {
			t.Fatal("空摘要后仍应能总结后续历史")
		}
	})
}

func TestSummaryTimeoutDropsOnlySnapshot(t *testing.T) {
	loadAgentConfig(t, config.ProviderConfig{Type: "openai", APIKey: "test-key"})
	synctest.Test(t, func(t *testing.T) {
		s := summarySession(t, nil)
		s.Summary = "旧摘要"
		s.Agent = fantasy.NewAgent(summaryModel{err: context.DeadlineExceeded})
		s.AppendMessage(fantasy.NewUserMessage(strings.Repeat("旧", config.Get().ChatSummaryThresholdTokens)), fantasy.NewUserMessage("近期消息"))
		s.MaybeSummarize("系统提示", nil)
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
		s := summarySession(t, &testAdapter{})
		s.Summary = "旧摘要"
		s.AppendMessage(
			fantasy.NewUserMessage(strings.Repeat("旧", config.Get().ChatSummaryThresholdTokens),
				fantasy.FilePart{MediaType: "image/png", Data: []byte("图片数据")}),
			fantasy.Message{Role: "assistant", Content: []fantasy.MessagePart{fantasy.ToolCallPart{ToolCallID: "1", ToolName: "读取文件", Input: "{}"}}},
			fantasy.Message{Role: "tool", Content: []fantasy.MessagePart{fantasy.ToolResultPart{ToolCallID: "1", Output: fantasy.ToolResultOutputContentText{Text: "读取成功"}}}},
		)
		resume := make(chan struct{})
		calls := 0
		var chatPrefix fantasy.Prompt
		model := summaryModel{generate: func(call fantasy.Call) string {
			calls++
			if len(call.Tools) != 0 || len(call.Prompt) != len(chatPrefix)+1 ||
				!reflect.DeepEqual(call.Prompt[:len(chatPrefix)], chatPrefix) {
				t.Error("摘要应复用聊天的系统提示词、旧摘要和待总结的原始消息，不携带工具")
			}
			last := call.Prompt[len(call.Prompt)-1]
			if last.Role != fantasy.MessageRoleUser || !strings.Contains(last.Content[0].(fantasy.TextPart).Text, "后台摘要") {
				t.Error("摘要指令应单独追加在末尾")
			}
			<-resume
			return "新摘要"
		}}
		model.stream = func(call fantasy.Call) fantasy.StreamResponse {
			// 最后一条用户消息保留为原文，不应参与本次摘要。
			chatPrefix = slices.Clone(call.Prompt[:len(call.Prompt)-1])
			return slices.Values([]fantasy.StreamPart{
				{Type: fantasy.StreamPartTypeToolCall, ID: "2", ToolCallName: "send_message", ToolCallInput: `{"segments":[]}`},
				{Type: fantasy.StreamPartTypeToolCall, ID: "3", ToolCallName: "finish_turn", ToolCallInput: "{}"},
				{Type: fantasy.StreamPartTypeFinish, FinishReason: fantasy.FinishReasonToolCalls},
			})
		}
		// 即使 Agent 配有默认工具，后台摘要也不能暴露它们。
		s.Agent = fantasy.NewAgent(model, fantasy.WithTools(buildTools(s)...))
		if _, err := Dispatch(t.Context(), s, userEvent("近期消息", true)); err != nil {
			t.Fatal(err)
		}
		s.MaybeSummarize("系统提示", nil)
		synctest.Wait()
		if calls != 1 || s.Running || len(s.GetMessage()) != 6 {
			t.Fatal("后台摘要应只启动一次，完成前应保留历史并释放会话")
		}
		if !s.ReceiveEvent(userEvent("新追问", true)) {
			t.Fatal("摘要期间应能接收新追问并启动下一轮")
		}
		close(resume)
		synctest.Wait()
		messages, needReply, _ := buildMessages("系统提示", s)
		if len(messages) != 6 || !needReply || !strings.Contains(messages[1].Content[0].(fantasy.TextPart).Text, "新摘要") {
			t.Fatal("新摘要应与保留的历史一起交给模型")
		}
		checkLastUserMessage(t, messages[:3], "近期消息")
		checkLastUserMessage(t, messages, "新追问")
	})
}
