// Package shell 提供审查和实际执行共用的命令参数及工作目录规则。
package shell

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

type Input struct {
	Command string `json:"command" description:"要执行的命令"`
	Cwd     string `json:"cwd,omitempty" description:"相对启动目录的工作目录，默认 workspace"`
}

// WorkingDir 在审查时只检查目录，执行时重新检查并创建缺失的目录。
func (in Input) WorkingDir(create bool) (string, error) {
	if strings.TrimSpace(in.Command) == "" || strings.ContainsRune(in.Command, 0) {
		return "", errors.New("命令为空或含非法字符")
	}
	cwd := in.Cwd
	if strings.TrimSpace(cwd) == "" {
		cwd = "workspace"
	}
	if !filepath.IsLocal(cwd) {
		return "", errors.New("工作目录必须在启动目录内")
	}
	cwd = filepath.Clean(cwd)
	root, err := os.OpenRoot(".")
	if err != nil {
		return "", err
	}
	defer root.Close()
	info, err := root.Stat(cwd)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if create {
			if err := root.MkdirAll(cwd, 0o755); err != nil {
				return "", err
			}
		}
	case err != nil:
		return "", err
	case !info.IsDir():
		return "", errors.New("工作目录指向了文件")
	}
	return filepath.Abs(cwd)
}
