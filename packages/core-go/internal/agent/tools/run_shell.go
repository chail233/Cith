package tools

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/agent/shell"
)

func NewRunShellTool() fantasy.AgentTool {
	return fantasy.NewParallelAgentTool("run_shell",
		"使用 "+shell.Name+" 执行命令，返回退出码及标准输出和错误。需要审批或转入后台时请等待结果通知，不要重复执行。",
		runShell)
}

func runShell(ctx context.Context, input shell.Input, _ fantasy.ToolCall) (fantasy.ToolResponse, error) {
	if err := ctx.Err(); err != nil {
		return fantasy.ToolResponse{}, err
	}
	dir, err := input.WorkingDir(true)
	if err != nil {
		return fantasy.NewTextErrorResponse("工作目录或命令无效：" + err.Error()), nil
	}
	cmd := shell.Command(ctx, input.Command)
	cmd.Dir = dir
	cmd.WaitDelay = 5 * time.Second
	var output shellOutput
	cmd.Stdout, cmd.Stderr = &output, &output
	err = cmd.Run()
	if ctx.Err() != nil {
		return fantasy.ToolResponse{}, ctx.Err()
	}
	var exitErr *exec.ExitError
	if err != nil && !errors.As(err, &exitErr) {
		return fantasy.NewTextErrorResponse("执行命令失败：" + err.Error()), nil
	}
	text := fmt.Sprintf("退出码 %d\n%s", cmd.ProcessState.ExitCode(), output.String())
	if err != nil {
		return fantasy.NewTextErrorResponse(text), nil
	}
	return fantasy.NewTextResponse(text), nil
}

const outputKeep = 4096

// 持续排空输出，只缓存足够容纳头尾各 4096 个 UTF-8 字符的字节。
type shellOutput struct {
	data []byte
}

func (o *shellOutput) Write(p []byte) (int, error) {
	const keep = outputKeep * utf8.UTFMax
	o.data = append(o.data, p...)
	if len(o.data) > 2*keep {
		copy(o.data[keep:], o.data[len(o.data)-keep:])
		o.data = o.data[:2*keep]
	}
	return len(p), nil
}

func (o *shellOutput) String() string {
	text := []rune(strings.TrimRight(string(o.data), "\r\n"))
	if len(text) == 0 {
		return "（无输出）"
	}
	if len(text) > 2*outputKeep {
		return string(text[:outputKeep]) + "\n[...输出过长，中间已截断...]\n" + string(text[len(text)-outputKeep:])
	}
	return string(text)
}
