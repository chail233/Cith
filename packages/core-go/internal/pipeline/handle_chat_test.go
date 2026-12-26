package pipeline

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/adapter/onebot"
	"github.com/chail233/Cith/packages/core-go/internal/config"
	"github.com/chail233/Cith/packages/core-go/internal/session"
)

func TestHandleChatCreatesAgentOnDemand(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"你好\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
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
		if config.LoadConfig("") == nil {
			t.Fatal("加载测试配置失败")
		}
	}

	ctx := Context{NormalEvent: adapter.NormalEvent{
		Adapter: onebot.NewServer(nil),
		Space:   adapter.Space{Channel: "onebot", From: "group", ID: dir},
		Message: []adapter.MessageSegment{{Type: "text", Data: map[string]any{"text": "你好"}}},
	}}
	s := session.GlobalSessionManager.GetSession(ctx.Space)
	loadConfig("openai-compatible")
	handleChat(&ctx)
	if s.Agent != nil {
		t.Fatal("未触发回复时不应创建 Agent")
	}

	ctx.Message = append(ctx.Message, adapter.MessageSegment{Type: "mention", Data: map[string]any{"isSelf": true}})
	s.Messages = []fantasy.Message{fantasy.NewUserMessage("你好")}
	loadConfig("unknown")
	handleChat(&ctx)
	if s.Agent != nil || s.Running.Load() {
		t.Fatal("创建失败后应释放运行状态，允许下次重试")
	}

	loadConfig("openai-compatible")
	handleChat(&ctx)
	if !ctx.Handled || s.Agent == nil || s.Running.Load() {
		t.Fatal("触发回复时应创建 Agent 并完成运行")
	}
	first := s.Agent
	ctx.Handled = false
	handleChat(&ctx)
	if !ctx.Handled || s.Agent != first {
		t.Fatal("同一会话应复用已有 Agent")
	}
}
