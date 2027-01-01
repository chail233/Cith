package session

import (
	"sync"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
)

var GlobalSessionManager Manager

type Manager struct {
	mu          sync.Mutex
	sessions    map[adapter.Space]*Session
	snapshotDir string
	unreadable  map[string]bool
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
	if m.snapshotDir != "" {
		path := snapshotPath(m.snapshotDir, space)
		if !m.unreadable[path] {
			session.snapshotPath = path
		}
	}
	m.sessions[space] = session
	return session
}
