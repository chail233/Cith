package session

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/agent/tools"
	"github.com/chail233/Cith/packages/core-go/internal/config"
	"github.com/chail233/Cith/packages/core-go/internal/memory"
)

type fixedSummary struct {
	fantasy.Agent
	text string
}

func (a fixedSummary) Generate(context.Context, fantasy.AgentCall) (*fantasy.AgentResult, error) {
	return &fantasy.AgentResult{Response: fantasy.Response{
		FinishReason: fantasy.FinishReasonStop,
		Content:      fantasy.ResponseContent{fantasy.TextContent{Text: a.text}},
	}}, nil
}

func TestSummaryMemory(t *testing.T) {
	t.Chdir(t.TempDir())
	const previous = "- 我使用 Go。\n- 小林喜欢茶。"
	const next = "- 我使用 Go。\n- 小林现在喜欢咖啡。"
	s := &Session{ID: "onebot:group:123"}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct{ Role, Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
			t.Error("缺少记忆请求", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var reply string
		switch calls.Add(1) {
		case 1:
			if !strings.Contains(req.Messages[0].Content, "「我」") {
				t.Error("应让记忆模型知道「我」是助手的固定实体名")
			}
			if req.Messages[len(req.Messages)-1].Content != previous {
				t.Error("应只推送被替换的旧摘要")
			}
			reply = `{"entities":[{"id":1,"type":"Person","name":"我"},{"id":2,"type":"Technology","name":"Go"}],"memories":[{"subject":1,"relation":"使用","object":2}]}`
		case 2:
			reply = `{"actions":[{"action":"ADD","subject":"我","relation":"使用","object":"Go"}],"merges":[]}`
		case 3:
			reply = "invalid"
		case 4:
			if req.Messages[len(req.Messages)-1].Content != next {
				t.Error("重试时应提交保留的旧摘要")
			}
			s.AppendMessage(fantasy.NewUserMessage("写入时收到的消息"))
			reply = `{"entities":[],"memories":[]}`
		default:
			t.Error("意外的模型调用")
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"choices":[{"index":0,"message":{"role":"assistant","content":%q},"finish_reason":"stop"}]}`, reply)
	}))
	defer server.Close()
	cfg := fmt.Sprintf(`{"onebot":{"owner":["42"],"targetUserId":[]},"providers":{"local":{"type":"openai-compatible","baseUrl":%q}},"models":{"chat":{"provider":"local","model":"test"}}}`, server.URL)
	if err := os.WriteFile("test.json", []byte(cfg), 0600); err != nil || config.LoadConfig("test.json") == nil {
		t.Fatal("加载配置失败", err)
	}
	if err := memory.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer memory.Close()

	summarize := func(text string) {
		snapshot := []fantasy.Message{fantasy.NewUserMessage("待总结")}
		s.AppendMessage(snapshot...)
		s.summarizing = true
		s.summarize(t.Context(), fixedSummary{text: text}, "系统提示", s.Summary, snapshot, 0, nil)
	}
	summarize(previous)
	summarize(previous)
	summarize("无")
	if s.Summary != previous || calls.Load() != 0 {
		t.Fatal("首次、摘要未变或无事实时不应推送")
	}
	summarize(next)
	if s.Summary != next || calls.Load() != 2 || len(s.GetMessage()) != 0 {
		t.Fatal("旧摘要写入后应更新会话摘要")
	}
	tool := tools.NewGetMemoryTool()
	result, err := tool.Run(t.Context(), fantasy.ToolCall{Name: "get_memory", Input: `{"queries":[{"subject":"我","relation":"使用"}]}`})
	if err != nil || result.IsError || !strings.Contains(result.Content, "我 → 使用 → Go") || strings.Contains(result.Content, "小林") || calls.Load() != 2 {
		t.Fatalf("查询应只返回匹配的事实，不返回整段摘要：%+v %v", result, err)
	}
	summarize("- 我正在测试。")
	if s.Summary != next || len(s.GetMessage()) != 1 || s.summarizing || calls.Load() != 3 {
		t.Fatal("写入失败应保留原文和上一版摘要，允许重试")
	}
	s.summarize(t.Context(), fixedSummary{text: "- 我正在测试。"}, "系统提示", s.Summary, s.GetMessage(), 0, nil)
	messages := s.GetMessage()
	if s.Summary != "- 我正在测试。" || len(messages) != 1 || messages[0].Content[0].(fantasy.TextPart).Text != "写入时收到的消息" {
		t.Fatal("重试成功后应仅删除被总结的消息")
	}
}
