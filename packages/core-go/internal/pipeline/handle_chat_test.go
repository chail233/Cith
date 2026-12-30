package pipeline

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/adapter/onebot"
	"github.com/chail233/Cith/packages/core-go/internal/config"
	"github.com/chail233/Cith/packages/core-go/internal/session"
)

func TestHandleChatCreatesAgentOnDemand(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	const messageJSON = `{"id":"42","name":"小明","message":[{"type":"text","data":{"text":"你好"}}]}`
	space := adapter.Space{Channel: "onebot", From: "group", ID: dir}
	a := onebot.NewServer(nil)
	var replies atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			ToolChoice json.RawMessage `json:"tool_choice"`
			Messages   []struct {
				Role    string
				Content json.RawMessage
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || len(request.Messages) == 0 {
			t.Errorf("读取模型消息失败: %v", err)
			http.Error(w, "无效请求", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		last := request.Messages[len(request.Messages)-1]
		if last.Role == "tool" {
			if string(request.ToolChoice) != `"required"` {
				t.Errorf("成功执行 send_message 后应要求模型选择工具: %s", request.ToolChoice)
			}
			fmt.Fprint(w, `data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"finish","type":"function","function":{"name":"finish_turn","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`, "\n\ndata: [DONE]\n\n")
			return
		}
		var content string
		if last.Role != "user" || json.Unmarshal(last.Content, &content) != nil || content != messageJSON {
			t.Errorf("模型未收到适配器生成的用户消息: %s", last.Content)
		}
		var choice struct{ Function struct{ Name string } }
		if json.Unmarshal(request.ToolChoice, &choice) != nil || choice.Function.Name != "send_message" {
			t.Errorf("待回复时未指定 send_message: %s", request.ToolChoice)
		}
		// 第一次工具执行前到达的追问，必须留给下一步回复。
		if replies.Add(1) == 1 {
			handleChat(&Context{NormalEvent: adapter.NormalEvent{
				Adapter: a, Space: space, MessageJSON: messageJSON,
				Message: []adapter.MessageSegment{{Type: "mention", Data: map[string]any{"isSelf": true}}},
			}})
		}
		fmt.Fprint(w, `data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"send_message","arguments":"{\"segments\":[]}"}}]},"finish_reason":"tool_calls"}]}`, "\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	loadConfig := func(kind string) {
		t.Helper()
		data := fmt.Sprintf(`{
			"owner":["1"], "targetGroupId":[], "llmTimeout":5000,
			"providers":{"test":{"type":%q,"baseUrl":%q}},
			"models":{"chat":{"provider":"test","model":"test"}}
		}`, kind, server.URL+"/v1")
		if err := os.WriteFile("config.json", []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		if config.LoadConfig("config.json") == nil {
			t.Fatal("加载测试配置失败")
		}
	}

	ctx := Context{NormalEvent: adapter.NormalEvent{
		Adapter: a,
		Space:   space,
		Message: []adapter.MessageSegment{{Type: "text", Data: map[string]any{"text": "你好"}}},
	}}
	loadConfig("openai-compatible")
	handleChat(&ctx)
	s := session.GlobalSessionManager.GetSession(space, nil)
	if s.Adapter != a || s.Agent != nil || ctx.Handled || len(s.GetMessage()) != 1 {
		t.Fatal("未触发回复时不应创建 Agent")
	}

	ctx.Message = append(ctx.Message, adapter.MessageSegment{Type: "mention", Data: map[string]any{"isSelf": true}})
	ctx.MessageJSON = messageJSON
	loadConfig("unknown")
	handleChat(&ctx)
	if s.Agent != nil || s.Running || !s.NeedReply {
		t.Fatal("创建失败后应释放运行状态并保留回复需求")
	}

	loadConfig("openai-compatible")
	handleChat(&ctx)
	if !ctx.Handled || s.Agent == nil || s.Running || s.NeedReply {
		t.Fatal("触发回复时应创建 Agent 并完成运行")
	}
	if replies.Load() != 2 {
		t.Fatal("首次回复不应清除推理期间收到的追问")
	}
	first := s.Agent
	ctx.Handled = false
	handleChat(&ctx)
	if !ctx.Handled || s.Agent != first {
		t.Fatal("同一会话应复用已有 Agent")
	}
}
