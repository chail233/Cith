//go:build unix

package shell

import (
	"context"
	"os"
	"os/exec"
	"syscall"
)

const Name = "Bash"

func Command(ctx context.Context, command string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "/bin/bash", "-c", command)
	// 使用独立进程组，让取消信号同时覆盖管道中的子进程。
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if err == syscall.ESRCH {
			return os.ErrProcessDone
		}
		return err
	}
	return cmd
}
