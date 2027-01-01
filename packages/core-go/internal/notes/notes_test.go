package notes

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notes.json")
	var m Manager
	if err := m.Load(path, 1); err != nil {
		t.Fatal(err)
	}
	first := m.Snapshot()
	if _, err := first.Apply("add", "", "我先确认结果。"); err != nil {
		t.Fatal(err)
	}
	if first.Prompt() != "" {
		t.Fatal("同一轮提示词不应变化")
	}
	view := m.Snapshot()
	if !strings.Contains(view.Prompt(), "[n1]") {
		t.Fatal(view.Prompt())
	}
	for _, text := range []string{"新的笔记", "我先确认结果。"} {
		if _, err := view.Apply("add", "", text); err == nil {
			t.Fatal("重复或超限的笔记不应写入")
		}
	}
	if _, err := view.Apply("update", "n1", "我先验证实际结果。"); err != nil {
		t.Fatal(err)
	}
	if _, err := view.Apply("delete", "n1", ""); err == nil {
		t.Fatal("旧快照不应删除新版本")
	}
	var restarted Manager
	if err := restarted.Load(path, 1); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(restarted.Snapshot().Prompt(), "我先验证实际结果。") {
		t.Fatal("重启后笔记丢失")
	}
	b, err := os.ReadFile(path + ".bak")
	if err != nil || !strings.Contains(string(b), "我先确认结果。") {
		t.Fatal("缺少上一版备份")
	}
	if _, err := restarted.Snapshot().Apply("delete", "n1", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.Snapshot().Apply("add", "", "我会检查回执。"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(restarted.Snapshot().Prompt(), "[n2]") {
		t.Fatal("已删除的编号被重用")
	}
}

func TestConcurrentNotes(t *testing.T) {
	var m Manager
	if err := m.Load(filepath.Join(t.TempDir(), "notes.json"), 5); err != nil {
		t.Fatal(err)
	}
	view := m.Snapshot()
	for _, text := range []string{"", "  ", "内容\n第二行", strings.Repeat("字", 201)} {
		if _, err := view.Apply("add", "", text); err == nil {
			t.Fatalf("接受了错误内容 %q", text)
		}
	}
	var wg sync.WaitGroup
	for _, text := range []string{"我会检查格式。", "我会复现问题。"} {
		wg.Go(func() {
			if _, err := view.Apply("add", "", text); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	v := m.Snapshot()
	if !strings.Contains(v.Prompt(), "检查格式") || !strings.Contains(v.Prompt(), "复现问题") {
		t.Fatal(v.Prompt())
	}
	if _, err := v.Apply("add", "", "我会检查格式。"); err == nil {
		t.Fatal("接受了重复内容")
	}
}

func TestFailedSaveAndInvalidFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notes.json")
	var m Manager
	if err := m.Load(path, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Snapshot().Apply("add", "", "原内容"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path + ".bak"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path+".bak", 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Snapshot().Apply("update", "n1", "新内容"); err == nil || !strings.Contains(m.Snapshot().Prompt(), "原内容") {
		t.Fatal("保存失败影响了内存中的笔记")
	}
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	var broken Manager
	if err := broken.Load(path, 2); err == nil || broken.Snapshot().Enabled() {
		t.Fatal("损坏的笔记不应启用")
	}
	if _, err := broken.Snapshot().Apply("add", "", "覆盖"); err == nil {
		t.Fatal("损坏后仍可写入")
	}
	if data, _ := os.ReadFile(path); string(data) != "{}" {
		t.Fatal("损坏的原文件被覆盖")
	}
}
