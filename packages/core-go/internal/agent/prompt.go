package agent

import (
	_ "embed"
	"errors"
	"os"
	"strings"
	"sync"

	"github.com/chail233/Cith/packages/core-go/internal/config"
)

//go:embed default_system.md
var defaultSystemPrompt string

var promptMu sync.Mutex

// buildSystemPrompt 按系统提示词、人格提示词的顺序组装，跳过空白内容。
func buildSystemPrompt() (string, error) {
	var parts []string
	for _, load := range []func() (string, error){loadSystemPrompt, loadPersonnalityPrompt} {
		prompt, err := load()
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(prompt) != "" {
			parts = append(parts, strings.Trim(prompt, "\r\n"))
		}
	}
	return strings.Join(parts, "\n\n"), nil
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
