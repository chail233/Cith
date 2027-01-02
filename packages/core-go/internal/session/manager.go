package session

import (
	"maps"
	"slices"
	"sync"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/background"
)

var GlobalSessionManager Manager

type Manager struct {
	summaries   *background.Runner
	mu          sync.Mutex
	sessions    map[adapter.Space]*Session
	snapshotDir string
	unreadable  map[string]bool
}

// Flush 在事件和摘要停止写入后，重试保存最新会话状态。
func (m *Manager) Flush() {
	m.mu.Lock()
	sessions := slices.Collect(maps.Values(m.sessions))
	m.mu.Unlock()
	for _, s := range sessions {
		s.save()
	}
}

func (m *Manager) GetSession(space adapter.Space, a adapter.Adapter) *Session {
	m.mu.Lock()
	defer m.mu.Unlock()

	if session := m.sessions[space]; session != nil {
		if session.Adapter == nil && a != nil {
			session.Adapter = a
		}
		return session
	}
	if m.sessions == nil {
		m.sessions = make(map[adapter.Space]*Session)
	}
	session := NewSession(space, a)
	session.summaries = m.summaries
	if m.snapshotDir != "" {
		path := snapshotPath(m.snapshotDir, space)
		if !m.unreadable[path] {
			session.snapshotPath = path
		}
	}
	m.sessions[space] = session
	return session
}
