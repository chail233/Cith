package session

import (
	"sync"
	"testing"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
)

func TestGetSessionIsolation(t *testing.T) {
	var manager Manager
	seen := make(map[string]bool)
	for _, space := range []adapter.Space{
		{Channel: "onebot", From: "user", ID: "42"},
		{Channel: "onebot", From: "group", ID: "42"},
		{Channel: "onebot", From: "user", ID: "43"},
		{Channel: "desktop", From: "user", ID: "42"},
		{Channel: "desktop", From: "user", ID: "42", ConversationID: "a"},
		{Channel: "desktop", From: "user", ID: "42", ConversationID: "b"},
		{Channel: "desktop", From: "user", ID: "42#a"},
	} {
		s := manager.GetSession(space, nil)
		if s.Agent != nil {
			t.Fatal("创建会话时不应提前创建 Agent")
		}
		if s.Space != space || s.ID == "" || seen[s.ID] {
			t.Fatalf("会话空间或 ID 冲突: %+v, %q", space, s.ID)
		}
		seen[s.ID] = true
		if manager.GetSession(space, nil) != s || NewSession(space, nil).ID != s.ID {
			t.Fatalf("未复用会话或 ID 不稳定: %+v", space)
		}
	}
}

func TestConcurrentGetSession(t *testing.T) {
	var manager Manager
	space := adapter.Space{Channel: "onebot", From: "group", ID: "42"}
	var sessions [32]*Session
	var wg sync.WaitGroup
	for i := range sessions {
		wg.Go(func() { sessions[i] = manager.GetSession(space, nil) })
	}
	wg.Wait()
	for _, s := range sessions {
		if s == nil || s != sessions[0] {
			t.Fatal("并发获取同一空间时应返回同一个会话")
		}
	}
}
