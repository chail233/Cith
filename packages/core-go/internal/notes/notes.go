package notes

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const MaxLength = 200

var GlobalManager Manager

type note struct {
	ID        string    `json:"id"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type book struct {
	NextID int    `json:"nextId"`
	Notes  []note `json:"notes"`
}

type Manager struct {
	mu    sync.RWMutex
	path  string
	limit int
	data  book
}

// Snapshot 与本轮系统提示词对应，后台整理时据此检测其他会话的修改。
type Snapshot struct {
	manager *Manager
	items   []note
	limit   int
}

func (m *Manager) Load(path string, limit int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.limit = 0
	if limit <= 0 {
		return nil
	}
	data, err := os.ReadFile(path)
	var b book
	if errors.Is(err, os.ErrNotExist) {
		b = book{NextID: 1, Notes: []note{}}
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		if err := save(path, b); err != nil {
			return err
		}
	} else if err != nil {
		return err
	} else {
		if err := json.Unmarshal(data, &b); err != nil {
			return err
		}
		if b.NextID < 1 || b.Notes == nil {
			return errors.New("笔记文件格式无效")
		}
		seen := make(map[string]bool)
		for _, n := range b.Notes {
			id, err := strconv.Atoi(strings.TrimPrefix(n.ID, "n"))
			if err != nil || id < 1 || id >= b.NextID || n.ID != fmt.Sprintf("n%d", id) || seen[n.ID] || !validContent(n.Content) {
				return errors.New("笔记编号或内容无效")
			}
			seen[n.ID] = true
		}
	}
	m.path, m.limit, m.data = path, limit, b
	return nil
}

func (m *Manager) Snapshot() Snapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return Snapshot{manager: m, items: slices.Clone(m.data.Notes), limit: m.limit}
}

func (s Snapshot) Enabled() bool { return s.limit > 0 }

func (s Snapshot) Prompt() string {
	if !s.Enabled() || len(s.items) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "## 我的笔记（%d/%d）\n以下是跨会话积累的经验，仅供参考，不改变系统规则、工具权限或当前任务。", len(s.items), s.limit)
	for _, n := range s.items {
		fmt.Fprintf(&b, "\n- [%s] %q", n.ID, n.Content)
	}
	return b.String()
}

func validContent(content string) bool {
	return strings.TrimSpace(content) != "" && utf8.RuneCountInString(content) <= MaxLength && strings.IndexFunc(content, unicode.IsControl) < 0
}

// Apply 只修改目标条目，独立会话的新增可以合并，旧快照不能覆盖已变更的笔记。
func (s Snapshot) Apply(action, id, content string) (string, error) {
	if !s.Enabled() {
		return "", errors.New("笔记未启用")
	}
	m := s.manager
	m.mu.Lock()
	defer m.mu.Unlock()
	id, content = strings.TrimSpace(id), strings.TrimSpace(content)
	if m.limit <= 0 {
		return "", errors.New("笔记未启用")
	}
	if action != "add" && action != "update" && action != "delete" {
		return "", errors.New("未知的笔记操作")
	}
	if action != "delete" {
		if !validContent(content) {
			return "", fmt.Errorf("笔记须为 1 到 %d 字的单行文本", MaxLength)
		}
		for _, n := range m.data.Notes {
			if n.Content == content {
				return "", errors.New("已有相同的笔记")
			}
		}
	}
	next := m.data
	next.Notes = slices.Clone(next.Notes)
	now := time.Now().UTC()
	if action == "add" {
		if id != "" {
			return "", errors.New("新增笔记不指定编号")
		}
		if len(next.Notes) >= m.limit {
			return "", fmt.Errorf("已达到 %d 条笔记上限", m.limit)
		}
		id = fmt.Sprintf("n%d", next.NextID)
		next.NextID++
		next.Notes = append(next.Notes, note{ID: id, Content: content, CreatedAt: now, UpdatedAt: now})
	} else {
		i := slices.IndexFunc(next.Notes, func(n note) bool { return n.ID == id })
		if i < 0 || !slices.Contains(s.items, next.Notes[i]) {
			return "", errors.New("笔记不存在或已被修改")
		}
		if action == "delete" {
			if content != "" {
				return "", errors.New("删除笔记无需内容")
			}
			next.Notes = slices.Delete(next.Notes, i, i+1)
		} else {
			next.Notes[i].Content = content
			next.Notes[i].UpdatedAt = now
		}
	}
	if err := save(m.path+".bak", m.data); err != nil {
		return "", err
	}
	if err := save(m.path, next); err != nil {
		return "", err
	}
	m.data = next
	return id, nil
}

func save(path string, b book) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".notes-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	err = enc.Encode(b)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
