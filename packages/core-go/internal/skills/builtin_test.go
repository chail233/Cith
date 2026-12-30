package skills

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEnsureSkillManager(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "skill-manager", "SKILL.md")
	ensure := func() {
		t.Helper()
		if err := EnsureSkillManager(dir); err != nil {
			t.Fatal(err)
		}
	}
	ensure()
	list := Discover(dir)
	if len(list) != 1 || list[0].Name != "skill-manager" || list[0].Description == "" {
		t.Fatalf("内置技能未被正确发现：%+v", list)
	}
	const custom = "用户自定义说明"
	if err := os.WriteFile(path, []byte(custom), 0o600); err != nil {
		t.Fatal(err)
	}
	ensure()
	if got, err := os.ReadFile(path); err != nil || string(got) != custom {
		t.Fatal("重复启动不应覆盖用户修改")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	ensure()
	if got := Discover(dir); len(got) != 1 || got[0] != list[0] {
		t.Fatal("入口文件缺失时应恢复内置技能")
	}
}
