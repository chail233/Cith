package app

import (
	"context"
	"os"
	"testing"
	"time"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/adapter/onebot"
	"github.com/chail233/Cith/packages/core-go/internal/agent/executor"
	"github.com/chail233/Cith/packages/core-go/internal/config"
	"github.com/chail233/Cith/packages/core-go/internal/scheduler"
	"github.com/chail233/Cith/packages/core-go/internal/session"
)

type wakeAgent struct {
	fantasy.Agent
	caller executor.ToolContext
}

func (a *wakeAgent) Stream(ctx context.Context, _ fantasy.AgentStreamCall) (*fantasy.AgentResult, error) {
	a.caller = executor.ToolContextFrom(ctx)
	return &fantasy.AgentResult{}, nil
}

func TestOnFireIdentity(t *testing.T) {
	t.Chdir(t.TempDir())
	cfg := `{"onebot":{"owner":["42"],"members":{"42":"小明"},"targetGroupId":["123"]},"providers":{"local":{"type":"openai-compatible","baseUrl":"http://localhost"}},"models":{"chat":{"provider":"local","model":"test"}}}`
	if err := os.WriteFile("test.json", []byte(cfg), 0600); err != nil || config.LoadConfig("test.json") == nil {
		t.Fatal("加载配置失败", err)
	}
	space := adapter.Space{Channel: onebot.Channel, From: "group", ID: "123", ConversationID: "wake"}
	job := scheduler.Job{ID: "test", CreatorID: "42", Space: space, Prompt: "测试唤醒", NextRun: time.Now()}
	if err := onFire(t.Context(), job); err == nil {
		t.Fatal("未注册的通道不应唤醒")
	}
	// 使用真实适配器的工具定义，不等待网络连接。
	a := struct{ adapter.Adapter }{onebot.NewServer(nil)}
	adapter.Register(space.Channel, a)
	defer adapter.Unregister(space.Channel)
	s := session.GlobalSessionManager.GetSession(space, a)
	agent := &wakeAgent{}
	s.Agent = agent
	if err := onFire(t.Context(), job); err != nil {
		t.Fatal(err)
	}
	if agent.caller.UserID != "42" || agent.caller.SenderName != "小明" || !agent.caller.IsAdmin || agent.caller.SessionID != s.ID {
		t.Fatalf("唤醒身份有误 %+v", agent.caller)
	}
	job.CreatorID = "43"
	if err := onFire(t.Context(), job); err != nil {
		t.Fatal(err)
	}
	if agent.caller.UserID != "43" || agent.caller.IsAdmin {
		t.Fatal("普通创建者不应获得管理员身份")
	}
	job.Space.ID = "456"
	if err := onFire(t.Context(), job); err == nil {
		t.Fatal("白名单外会话不应唤醒")
	}
}
