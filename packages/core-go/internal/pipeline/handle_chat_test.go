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

type customChatAdapter struct{ adapter.Adapter }

func (customChatAdapter) ResolveAccess(adapter.Space, string, string) adapter.Access {
	return adapter.Access{SenderName: "访客", IsTarget: true}
}

func (customChatAdapter) DecideChat(event adapter.NormalEvent, state adapter.ChatState) adapter.ChatDecision {
	if event.UserID == "1" && state.MsgCountWithoutReply == 2 {
		return adapter.WakeAgent
	}
	return adapter.RecordOnly
}

func TestAdapterChatDecision(t *testing.T) {
	// 同一用户 ID 和提及消息在另一通道不应套用 OneBot 的管理员和强制回复规则。
	space := adapter.Space{Channel: "custom", From: "user", ID: t.TempDir()}
	e := adapter.NormalEvent{
		Adapter: customChatAdapter{}, Space: space, UserID: "1",
		Message:     []adapter.MessageSegment{{Type: "mention", Data: map[string]any{"isSelf": true}}},
		MessageJSON: "你好",
	}
	pipe := NewPipeline()
	ctx := pipe.buildContext(e)
	if ctx.IsAdmin || !ctx.IsTarget || ctx.SenderName != "访客" {
		t.Fatal("应使用当前适配器提供的身份和访问权限")
	}
	s := session.GlobalSessionManager.GetSession(space, e.Adapter)
	s.Running = true
	defer s.AbortRun()
	pipe.Run(t.Context(), e)
	if s.MsgCountWithoutReply.Load() != 1 {
		t.Fatal("第一条消息应参与当前通道的主动聊天计数")
	}
	pipe.Run(t.Context(), e)
	if !s.NextStream() {
		t.Fatal("达到当前通道阈值后应唤醒")
	}
	if _, _, needReply, _ := s.PrepareMessages(); needReply {
		t.Fatal("主动唤醒不应强制回复")
	}
}

func TestHandleChatWake(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, tc := range []struct {
		name, from       string
		mention, enabled bool
		limit, count     int
		wake, needReply  bool
	}{
		{"私聊", "user", false, false, 20, 1, true, true},
		{"群聊提及自己", "group", true, false, 20, 1, true, true},
		{"群聊提及优先于主动唤醒", "group", true, true, 1, 1, true, true},
		{"未达阈值", "group", false, true, 2, 1, false, false},
		{"达到阈值", "group", false, true, 2, 2, true, false},
		{"超过阈值", "group", false, true, 2, 3, true, false},
		{"关闭主动聊天", "group", false, false, 1, 2, false, false},
		{"零阈值", "group", false, true, 0, 1, false, false},
		{"负阈值", "group", false, true, -1, 1, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := fmt.Sprintf(`{
				"onebot":{"owner":["1"], "targetGroupId":[], "enableProactiveChat":%t, "proactiveChatLimit":%d},
				"providers":{"test":{"type":"openai","apiKey":"test-key"}},
				"models":{"chat":{"provider":"test","model":"test"}}
			}`, tc.enabled, tc.limit)
			if err := os.WriteFile("config.json", []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
			if config.LoadConfig("config.json") == nil {
				t.Fatal("加载测试配置失败")
			}
			ctx := Context{NormalEvent: adapter.NormalEvent{
				Adapter:     onebot.NewServer(nil),
				Space:       adapter.Space{Channel: "onebot", From: tc.from, ID: t.TempDir()},
				MessageJSON: "你好",
			}}
			if tc.mention {
				ctx.Message = []adapter.MessageSegment{{Type: "mention", Data: map[string]any{"isSelf": true}}}
			}
			// 模拟正在执行的会话，直接检查新消息是否触发续跑和强制回复。
			s := session.GlobalSessionManager.GetSession(ctx.Space, nil)
			s.Running = true
			defer s.AbortRun()
			for range tc.count {
				handleChat(t.Context(), &ctx)
			}
			if got := int(s.MsgCountWithoutReply.Load()); got != tc.count {
				t.Fatalf("运行期间收到的消息数为 %d，期望 %d", got, tc.count)
			}
			wake := s.NextStream()
			messages, _, needReply, _ := s.PrepareMessages()
			if wake != tc.wake || needReply != tc.needReply || len(messages) != tc.count {
				t.Fatalf("唤醒=%v，强制回复=%v，记录消息数=%d", wake, needReply, len(messages))
			}
		})
	}
}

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
			handleChat(t.Context(), &Context{NormalEvent: adapter.NormalEvent{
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
			"onebot":{"owner":["1"], "targetGroupId":[]}, "llmTimeout":5000,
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
	handleChat(t.Context(), &ctx)
	s := session.GlobalSessionManager.GetSession(space, nil)
	if s.Adapter != a || s.Agent != nil || ctx.Handled || len(s.GetMessage()) != 1 {
		t.Fatal("未触发回复时不应创建 Agent")
	}

	ctx.Message = append(ctx.Message, adapter.MessageSegment{Type: "mention", Data: map[string]any{"isSelf": true}})
	ctx.MessageJSON = messageJSON
	loadConfig("unknown")
	handleChat(t.Context(), &ctx)
	if s.Agent != nil || s.Running || !s.NeedReply {
		t.Fatal("创建失败后应释放运行状态并保留回复需求")
	}

	loadConfig("openai-compatible")
	handleChat(t.Context(), &ctx)
	if !ctx.Handled || s.Agent == nil || s.Running || s.NeedReply {
		t.Fatal("触发回复时应创建 Agent 并完成运行")
	}
	if replies.Load() != 2 {
		t.Fatal("首次回复不应清除推理期间收到的追问")
	}
	first := s.Agent
	ctx.Handled = false
	handleChat(t.Context(), &ctx)
	if !ctx.Handled || s.Agent != first {
		t.Fatal("同一会话应复用已有 Agent")
	}
}
