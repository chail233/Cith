package session

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/adapter/onebot"
	"github.com/chail233/Cith/packages/core-go/internal/background"
	"github.com/chail233/Cith/packages/core-go/internal/config"
	"github.com/chail233/Cith/packages/core-go/internal/event"
)

func loadSessions(t *testing.T, dir string) *Manager {
	t.Helper()
	m := &Manager{}
	if err := m.Load(dir, nil); err != nil {
		t.Fatal(err)
	}
	return m
}

type blockingSummary struct {
	fantasy.Agent
	started chan struct{}
}

func (a blockingSummary) Generate(ctx context.Context, _ fantasy.AgentCall) (*fantasy.AgentResult, error) {
	a.started <- struct{}{}
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestShutdownPreservesSummaryInput(t *testing.T) {
	t.Chdir(t.TempDir())
	cfg := `{"onebot":{"owner":["42"],"targetUserId":[]},"chatSummaryThresholdTokens":1,"providers":{"local":{"type":"openai-compatible","baseUrl":"http://localhost"}},"models":{"chat":{"provider":"local","model":"test"}}}`
	if err := os.WriteFile("test.json", []byte(cfg), 0600); err != nil || config.LoadConfig("test.json") == nil {
		t.Fatal("加载配置失败", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	dir := t.TempDir()
	runner := background.New(ctx, 1)
	var m Manager
	if err := m.Load(dir, runner); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{}, 2)
	for _, id := range []string{"running", "queued"} {
		s := m.GetSession(adapter.Space{ID: id}, nil)
		s.Agent = blockingSummary{started: started}
		s.Summary = "旧摘要"
		s.AppendMessage(fantasy.NewUserMessage("待总结原文"), fantasy.NewUserMessage("最新消息"))
		s.MaybeSummarize("系统提示", nil)
		if id == "running" {
			select {
			case <-started:
			case <-time.After(3 * time.Second):
				t.Fatal("摘要未启动")
			}
		}
	}
	cancel()
	runner.StopAndWait()
	if len(started) != 0 {
		t.Fatal("退出后不应为排队的摘要调用模型")
	}
	m.Flush()
	restored := loadSessions(t, dir)
	for _, s := range m.sessions {
		s.MaybeSummarize("系统提示", nil)
		got := restored.GetSession(s.Space, nil)
		if s.summarizing || got.Summary != "旧摘要" || len(got.GetMessage()) != 2 {
			t.Fatalf("退出应保留原文并释放摘要标记，出错会话 %s", s.ID)
		}
	}
}

func TestSessionRestart(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sessions")
	m := loadSessions(t, dir)
	space := adapter.Space{Channel: "onebot", From: "group", ID: "42", ConversationID: "话题/一"}
	s := m.GetSession(space, onebot.NewServer(nil))
	other := space
	other.ConversationID = "话题/二"
	idle := m.GetSession(other, nil)
	idle.MsgCountWithoutReply.Add(1)
	idle.ReceiveEvent(event.Event{Message: fantasy.NewUserMessage("普通群消息")})
	s.AppendMessage(fantasy.NewUserMessage("旧消息"))
	s.summarize(t.Context(), fixedSummary{text: "- 我已完成第一步。"}, "", "", s.GetMessage(), 0, nil)
	restored := loadSessions(t, dir).GetSession(space, nil)
	if restored.Summary != "- 我已完成第一步。" || len(restored.GetMessage()) != 0 {
		t.Fatal("后台摘要没有替换原消息快照")
	}

	path := ".cith/images/" + strings.Repeat("a", 64) + "/" + strings.Repeat("b", 64) + ".png"
	user := fantasy.NewUserMessage(path, fantasy.FilePart{MediaType: "image/png", Data: []byte("原图")})
	s.ReceiveEvent(event.Event{Message: user, NeedReply: true})
	s.PrepareMessages()
	s.MarkReplied()
	if loadSessions(t, dir).GetSession(space, nil).NeedReply {
		t.Fatal("回复完成后重启不应再次要求回复")
	}
	pending := fantasy.NewUserMessage("追问")
	s.ReceiveEvent(event.Event{Message: pending, NeedReply: true, IsAdmin: true})
	call := fantasy.Message{Role: "assistant", Content: []fantasy.MessagePart{fantasy.ToolCallPart{ToolCallID: "1", ToolName: "view_image", Input: "{}"}}}
	result := fantasy.Message{Role: "tool", Content: []fantasy.MessagePart{fantasy.ToolResultPart{ToolCallID: "1", Output: fantasy.ToolResultOutputContentMedia{MediaType: "image/png", Data: "YWJj", Text: "配图"}}}}
	s.AppendMessage(call, result)

	restarted := loadSessions(t, dir)
	if _, ok := restarted.ImageReferences()[path]; !ok {
		t.Fatal("首次访问前应保护历史中引用的图片")
	}
	a := onebot.NewServer(nil)
	got := restarted.GetSession(space, a)
	if got.Running || got.Agent != nil || got.Adapter != a || !got.NeedReply || got.ID != s.ID || got.Summary != s.Summary {
		t.Fatal("未恢复会话状态或错误复用了运行时对象")
	}
	messages, _, _, _ := got.PrepareMessages()
	if !reflect.DeepEqual(messages, []fantasy.Message{user, call, result, pending}) {
		t.Fatalf("恢复时消息、工具配对或排队顺序错误：%#v", messages)
	}
	idle = restarted.GetSession(other, nil)
	if idle.MsgCountWithoutReply.Load() != 1 || idle.NeedReply || !reflect.DeepEqual(idle.GetMessage(), []fantasy.Message{fantasy.NewUserMessage("普通群消息")}) {
		t.Fatal("普通群消息或计数未独立恢复")
	}
}

func TestSessionSnapshotIsolation(t *testing.T) {
	dir := t.TempDir()
	m := loadSessions(t, dir)
	bad := adapter.Space{Channel: "onebot", From: "group", ID: "42"}
	m.GetSession(bad, nil).AppendMessage(fantasy.NewUserMessage("旧消息"))
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Fatal("没有生成独立快照", err)
	}
	path := filepath.Join(dir, files[0].Name())
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	good := bad
	good.From = "user"
	s := m.GetSession(good, nil)
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() { s.AppendMessage(fantasy.NewUserMessage(fmt.Sprint(i))) })
	}
	wg.Wait()
	restarted := loadSessions(t, dir)
	if !reflect.DeepEqual(restarted.GetSession(good, nil).GetMessage(), s.GetMessage()) {
		t.Fatal("并发写入丢失消息或损坏快照影响了其他会话")
	}
	restarted.GetSession(bad, nil).AppendMessage(fantasy.NewUserMessage("新消息"))
	if b, err := os.ReadFile(path); err != nil || string(b) != "{" {
		t.Fatal("不应覆盖损坏的会话文件")
	}
}

func TestSnapshotSaveFailure(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sessions")
	space := adapter.Space{Channel: "onebot", From: "group", ID: "1"}
	s := loadSessions(t, dir).GetSession(space, nil)
	s.AppendMessage(fantasy.NewUserMessage("第一条"))
	// 快照目录暂时不可用，内存中的历史应继续增长。
	offline := dir + ".offline"
	if err := os.Rename(dir, offline); err != nil {
		t.Fatal(err)
	}
	s.AppendMessage(fantasy.NewUserMessage("第二条"))
	if err := os.Rename(offline, dir); err != nil {
		t.Fatal(err)
	}
	if len(loadSessions(t, dir).GetSession(space, nil).GetMessage()) != 1 {
		t.Fatal("写入失败不应破坏上一版快照")
	}
	s.AppendMessage(fantasy.NewUserMessage("第三条"))
	if len(loadSessions(t, dir).GetSession(space, nil).GetMessage()) != 3 {
		t.Fatal("恢复写入时未补存之前失败的消息")
	}
}
