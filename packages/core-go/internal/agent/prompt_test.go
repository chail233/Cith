package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chail233/Cith/packages/core-go/internal/notes"
)

func TestSkillPrompt(t *testing.T) {
	t.Chdir(t.TempDir())
	prompt := func() string {
		t.Helper()
		got, err := buildSystemPrompt(notes.Snapshot{})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	write := func(dir, content string) {
		t.Helper()
		path := filepath.Join(".cith", "skills", dir)
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "SKILL.md"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	base := prompt()
	write("broken", "---\nname: invalid-skill\n---\ndescription: 正文里的描述")
	write("unfinished", "---\nname: unfinished\ndescription: 缺少结束标记")
	if prompt() != base {
		t.Fatal("无有效技能时不应修改提示词")
	}

	write("reports", "\ufeff---\r\nname: 'weekly'\r\ndescription: >-\r\n  汇总\r\n  周报\r\n---\r\n内部操作步骤")
	write("docs", "---\nname: reader\ndescription: \"阅读: PDF\"\nmetadata:\n  tag: 隐藏标签\n---\n内部操作步骤")
	got := strings.TrimPrefix(prompt(), base)
	for _, want := range []string{".cith/skills/docs", "reader", "阅读: PDF", ".cith/skills/reports", "weekly", "汇总 周报"} {
		if !strings.Contains(got, want) {
			t.Fatalf("技能列表缺少 %q，实际为 %s", want, got)
		}
	}
	if strings.Contains(got, "内部操作步骤") || strings.Contains(got, "隐藏标签") ||
		strings.Index(got, "reader") > strings.Index(got, "weekly") {
		t.Fatalf("技能列表应仅包含按目录排序的元数据，实际为 %s", got)
	}
	write("docs", "---\nname: reader\ndescription: 新描述\n---\n")
	if err := os.Remove(".cith/skills/reports/SKILL.md"); err != nil {
		t.Fatal(err)
	}
	if next := prompt(); !strings.Contains(next, "新描述") || strings.Contains(next, "weekly") {
		t.Fatal("重新构建提示词时应更新技能列表")
	}
}
