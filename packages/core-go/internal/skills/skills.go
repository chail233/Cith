package skills

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/goccy/go-yaml"
)

type Skill struct {
	Dir         string `json:"dir" yaml:"-"`
	Name        string `json:"name" yaml:"name"`
	Description string `json:"description" yaml:"description"`
}

func Discover(root string) []Skill {
	entries, err := os.ReadDir(root)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			slog.Warn("扫描技能目录失败", "目录", root, "错误", err)
		}
		return nil
	}
	var list []Skill
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join(root, entry.Name())
		skill, err := load(dir)
		if err != nil {
			slog.Warn("跳过无效技能", "目录", dir, "错误", err)
			continue
		}
		list = append(list, skill)
	}
	return list
}

func load(dir string) (Skill, error) {
	file, err := os.OpenInRoot(dir, "SKILL.md")
	if err != nil {
		return Skill{}, err
	}
	defer file.Close()

	// 限制头部读取量，避免缺少结束标记时把整个正文读入内存。
	scanner := bufio.NewScanner(io.LimitReader(file, 64<<10))
	if !scanner.Scan() || strings.TrimSpace(strings.TrimPrefix(scanner.Text(), "\ufeff")) != "---" {
		return Skill{}, errors.New("缺少 YAML 头部")
	}
	var header bytes.Buffer
	for scanner.Scan() {
		if strings.TrimRight(scanner.Text(), " \t") == "---" {
			var skill Skill
			if err := yaml.Unmarshal(header.Bytes(), &skill); err != nil {
				return Skill{}, err
			}
			skill.Name = strings.TrimSpace(skill.Name)
			skill.Description = strings.TrimSpace(skill.Description)
			if skill.Name == "" || skill.Description == "" {
				return Skill{}, errors.New("技能缺少 name 或 description")
			}
			skill.Dir = filepath.ToSlash(dir)
			return skill, nil
		}
		header.Write(scanner.Bytes())
		header.WriteByte('\n')
	}
	if err := scanner.Err(); err != nil {
		return Skill{}, err
	}
	return Skill{}, errors.New("YAML 头部缺少结束标记或超过 64 KiB")
}
