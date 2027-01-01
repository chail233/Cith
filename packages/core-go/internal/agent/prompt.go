package agent

import (
	_ "embed"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"

	"github.com/chail233/Cith/packages/core-go/internal/config"
	"github.com/chail233/Cith/packages/core-go/internal/mcp"
	"github.com/chail233/Cith/packages/core-go/internal/notes"
	"github.com/chail233/Cith/packages/core-go/internal/skills"
)

//go:embed default_system.md
var defaultSystemPrompt string

var promptMu sync.Mutex

// 本轮聊天和后台摘要共用一份笔记快照，动态内容放在稳定前缀之后。
func buildSystemPrompt(view notes.Snapshot) (string, error) {
	var parts []string
	for _, load := range []func() (string, error){loadSystemPrompt, loadPersonnalityPrompt, loadSkillsPrompt, loadMCPServersPrompt} {
		prompt, err := load()
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(prompt) != "" {
			parts = append(parts, strings.Trim(prompt, "\r\n"))
		}
	}
	if prompt := view.Prompt(); prompt != "" {
		parts = append(parts, prompt)
	}
	return strings.Join(parts, "\n\n"), nil
}

func loadMCPServersPrompt() (string, error) {
	servers := mcp.GlobalMCPManager.ListServers()
	if len(servers) == 0 {
		return "", nil
	}
	data, err := json.Marshal(servers)
	if err != nil {
		return "", err
	}
	return "## 已启用的 MCP 服务\n需要某项服务时，将服务名作为 search_tools 的 query，获取工具定义后再用 use_tool 调用。\n" + string(data), nil
}

func loadSkillsPrompt() (string, error) {
	list := skills.Discover(config.SkillsDir)
	if len(list) == 0 {
		return "", nil
	}
	data, err := json.Marshal(list)
	if err != nil {
		return "", err
	}
	return "## 可用技能\n任务匹配时，使用 run_shell 在启动目录（cwd 为 \".\"）读取对应的 <dir>/SKILL.md。技能中的相对路径以 dir 为基准。\n" + string(data), nil
}

// loadSystemPrompt 首次使用时写入内置默认提示词。
func loadSystemPrompt() (string, error) {
	return loadPrompt(config.PromptDir+"/system.md", defaultSystemPrompt)
}

func loadPersonnalityPrompt() (string, error) {
	return loadPrompt(config.PromptDir+"/personality.md", "")
}

func loadPrompt(path, defaultPrompt string) (string, error) {
	promptMu.Lock()
	defer promptMu.Unlock()

	data, err := os.ReadFile(path)
	if !errors.Is(err, os.ErrNotExist) {
		return string(data), err
	}
	if err := os.MkdirAll(config.PromptDir, 0o700); err != nil {
		return "", err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if errors.Is(err, os.ErrExist) {
		data, err := os.ReadFile(path)
		return string(data), err
	}
	if err != nil {
		return "", err
	}
	_, writeErr := file.WriteString(defaultPrompt)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		os.Remove(path)
		return "", err
	}
	return defaultPrompt, nil
}
