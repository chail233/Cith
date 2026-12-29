package executor

import (
	"fmt"
	"sync"
)

var GlobalToolTaskManager ToolTaskManager

type ToolTaskManager struct {
	mu    sync.RWMutex
	tasks map[string]*ToolTask
}

func (m *ToolTaskManager) register(t *ToolTask) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	id := t.task.ID
	if _, exists := m.tasks[id]; exists {
		return fmt.Errorf("工具任务 %s 已注册", id)
	}
	if m.tasks == nil {
		m.tasks = make(map[string]*ToolTask)
	}
	m.tasks[id] = t
	return nil
}

func (m *ToolTaskManager) Get(id string) (ToolTaskSnapshot, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	t, ok := m.tasks[id]
	if !ok {
		return ToolTaskSnapshot{}, false
	}
	return t.snapshot(), true
}

func (m *ToolTaskManager) List(sessionID string) []ToolTaskSnapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var list []ToolTaskSnapshot
	for _, t := range m.tasks {
		if t.context.SessionID == sessionID {
			list = append(list, t.snapshot())
		}
	}
	return list
}

func (m *ToolTaskManager) Cancel(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	t, ok := m.tasks[id]
	if !ok {
		return fmt.Errorf("工具任务 %s 不存在", id)
	}
	if t.approval.Status == ApprovalPending {
		t.approval.Status = ApprovalCancelled
	}
	t.task.Cancel()
	return nil
}
