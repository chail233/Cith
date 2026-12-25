package session

import (
	"sync"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
)

var GlobalSessionManager Manager = Manager{}

type Manager struct {
	mu       sync.Mutex
	sessions map[adapter.Space]*Session
}

func (m *Manager) GetSession(space adapter.Space) *Session {
	m.mu.Lock()
	defer m.mu.Unlock()

	if session := m.sessions[space]; session != nil {
		return session
	}
	if m.sessions == nil {
		m.sessions = make(map[adapter.Space]*Session)
	}
	session := NewSession(space)
	m.sessions[space] = session
	return session
}
