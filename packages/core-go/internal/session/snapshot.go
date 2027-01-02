package session

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/background"
)

type sessionSnapshot struct {
	Space                adapter.Space     `json:"space"`
	Messages             []fantasy.Message `json:"messages"`
	Summary              string            `json:"summary"`
	NeedReply            bool              `json:"needReply"`
	MsgCountWithoutReply int32             `json:"msgCountWithoutReply"`
}

// 使用完整会话空间生成文件名，避免通道、群组和子会话串线。
func snapshotPath(dir string, space adapter.Space) string {
	key, _ := json.Marshal(space)
	return filepath.Join(dir, fmt.Sprintf("%x.json", sha256.Sum256(key)))
}

// Load 在启动时恢复全部会话，让图片清理也能看到尚未再次访问的会话。
func (m *Manager) Load(dir string, summaries *background.Runner) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.summaries = summaries
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	m.snapshotDir = dir
	m.sessions = make(map[adapter.Space]*Session)
	m.unreadable = make(map[string]bool)
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		var state sessionSnapshot
		data, err := os.ReadFile(path)
		if err == nil {
			err = json.Unmarshal(data, &state)
		}
		if err == nil && snapshotPath(dir, state.Space) != path {
			err = errors.New("快照与会话空间不匹配")
		}
		if err != nil {
			m.unreadable[path] = true
			slog.Warn("读取会话快照失败，保留原文件并跳过该会话的持久化", "文件", path, "错误", err)
			continue
		}
		s := NewSession(state.Space, nil)
		s.summaries = summaries
		s.snapshotPath = path
		s.messages = state.Messages
		s.Summary = state.Summary
		s.NeedReply = state.NeedReply
		s.MsgCountWithoutReply.Store(state.MsgCountWithoutReply)
		m.sessions[s.Space] = s
	}
	return nil
}

func (s *Session) snapshot() sessionSnapshot {
	s.msgLock.Lock()
	defer s.msgLock.Unlock()
	state := sessionSnapshot{
		Space:                s.Space,
		Messages:             slices.Clone(s.messages),
		Summary:              s.Summary,
		NeedReply:            s.NeedReply,
		MsgCountWithoutReply: s.MsgCountWithoutReply.Load(),
	}
	// 未消费事件只保留消息与回复需求，重启时不重放操作或继承调用者权限。
	for _, e := range s.pendingEvents {
		state.Messages = append(state.Messages, e.Message)
		state.NeedReply = state.NeedReply || e.NeedReply
	}
	return state
}

func (s *Session) save() {
	if s.snapshotPath == "" {
		return
	}
	// 同一会话按顺序取快照并落盘，写文件期间不占用消息锁。
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	if err := writeSnapshot(s.snapshotPath, s.snapshot()); err != nil {
		slog.Warn("保存会话快照失败", "会话", s.ID, "错误", err)
	}
}

func writeSnapshot(path string, state sessionSnapshot) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".session-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := errors.Join(json.NewEncoder(f).Encode(state), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
