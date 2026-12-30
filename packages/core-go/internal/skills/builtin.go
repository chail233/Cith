package skills

import (
	_ "embed"
	"errors"
	"os"
)

//go:embed builtin/skill-manager/SKILL.md
var skillManager []byte

// EnsureSkillManager 仅补建缺失的内置技能，保留用户修改。
func EnsureSkillManager(dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.MkdirAll("skill-manager", 0o700); err != nil {
		return err
	}
	const path = "skill-manager/SKILL.md"
	file, err := root.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = file.Write(skillManager)
	if err := errors.Join(err, file.Close()); err != nil {
		_ = root.Remove(path)
		return err
	}
	return nil
}
