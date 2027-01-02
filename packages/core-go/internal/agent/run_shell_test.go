package agent

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/agent/executor"
	"github.com/chail233/Cith/packages/core-go/internal/event"
	"github.com/chail233/Cith/packages/core-go/internal/session"
)

func registeredShell(t *testing.T) fantasy.AgentTool {
	t.Helper()
	setupToolManager(t)
	t.Chdir(t.TempDir())
	for _, tool := range buildTools(session.NewSession(adapter.Space{}, &testAdapter{})) {
		if tool.Info().Name == "run_shell" {
			return tool
		}
	}
	t.Fatal("未注册 run_shell")
	return nil
}

func shellCall(t *testing.T, ctx context.Context, tool fantasy.AgentTool, command, cwd string) fantasy.ToolResponse {
	t.Helper()
	input, err := json.Marshal(map[string]string{"command": command, "cwd": cwd})
	if err != nil {
		t.Fatal(err)
	}
	response, err := tool.Run(ctx, fantasy.ToolCall{ID: "shell-1", Name: "run_shell", Input: string(input)})
	if err != nil {
		t.Fatal(err)
	}
	return response
}

func TestRunShell(t *testing.T) {
	tool := registeredShell(t)
	if info := tool.Info(); !slices.Equal(info.Required, []string{"command"}) || info.Parameters["cwd"] == nil {
		t.Fatalf("参数定义错误: %+v", info)
	}
	ctx := executor.WithTaskNotify(t.Context(), func(context.Context, event.Event) { t.Error("同步完成不应回调") })
	command := `printf '%s\n' "$BASH_VERSION" "你好 $PWD" | tail -n 1`
	if runtime.GOOS == "windows" {
		command = `Write-Output "你好 $PWD" | Select-Object -First 1`
	}
	for _, cwd := range []string{"", ".", "子目录/with spaces"} {
		got := shellCall(t, ctx, tool, command, cwd)
		if cwd == "" {
			cwd = "workspace"
		}
		dir, _ := filepath.Abs(cwd)
		if got.IsError || !strings.Contains(got.Content, "退出码 0") || !strings.Contains(got.Content, "你好 "+dir) {
			t.Fatalf("命令输出或工作目录不正确: %s", got.Content)
		}
	}
	command = "echo failed >&2; exit 7"
	if runtime.GOOS == "windows" {
		command = "[Console]::Error.WriteLine('failed'); exit 7"
	}
	if got := shellCall(t, ctx, tool, command, ""); !got.IsError || !strings.Contains(got.Content, "退出码 7") || !strings.Contains(got.Content, "failed") {
		t.Fatalf("失败回执丢失退出码或标准错误: %s", got.Content)
	}
}

func TestRunShellReview(t *testing.T) {
	tool := registeredShell(t)
	requests := make(chan executor.ApprovalRequest, 1)
	events := make(chan event.Event, 1)
	ctx := executor.WithTaskNotify(t.Context(), func(_ context.Context, e event.Event) { events <- e })
	ctx = executor.WithApprovalRequest(ctx, func(req executor.ApprovalRequest) error {
		requests <- req
		return nil
	})
	for _, input := range [][2]string{{" ", ""}, {"echo ok", "../outside"}, {"echo ok", t.TempDir()}, {"echo bad\x00", ""}} {
		if got := shellCall(t, ctx, tool, input[0], input[1]); !got.IsError {
			t.Fatalf("应拒绝非法参数: %v", input)
		}
	}
	got := shellCall(t, ctx, tool, "node --eval 'console.log(1)'", "")
	if got.IsError || !strings.Contains(got.Content, "waiting_approval") {
		t.Fatalf("应进入审批: %s", got.Content)
	}
	if _, err := os.Stat("workspace"); !os.IsNotExist(err) {
		t.Fatal("审批前不应创建工作目录")
	}
	select {
	case req := <-requests:
		if err := executor.GlobalToolTaskManager.Reject(req.TaskID, "owner", "拒绝"); err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("未收到审批通知")
	}
	select {
	case e := <-events:
		if e.Type != event.ToolRejected {
			t.Fatalf("拒绝后收到非预期事件: %s", e.Type)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("未收到拒绝结果")
	}
}

func TestRunShellApproved(t *testing.T) {
	tool := registeredShell(t)
	command := "node --eval 'console.log(12345)'"
	if _, err := exec.LookPath("node"); err != nil {
		if _, err := exec.LookPath("python3"); runtime.GOOS == "windows" || err != nil {
			t.Skip("缺少触发审批测试所需的解释器")
		}
		command = "python3 -c 'print(12345)'"
	}
	events := make(chan event.Event, 1)
	ctx := executor.WithTaskNotify(t.Context(), func(_ context.Context, e event.Event) { events <- e })
	ctx = executor.WithApprovalRequest(ctx, func(req executor.ApprovalRequest) error {
		return executor.GlobalToolTaskManager.Approve(req.TaskID, "owner")
	})
	got := shellCall(t, ctx, tool, command, "approved")
	var receipt struct{ TaskID, Status string }
	if json.Unmarshal([]byte(got.Content), &receipt) != nil || receipt.Status != "waiting_approval" {
		t.Fatalf("调用应先进入审批: %s", got.Content)
	}
	select {
	case e := <-events:
		text := e.Message.Content[0].(fantasy.TextPart).Text
		if e.Type != event.ToolCompleted || !strings.Contains(text, receipt.TaskID) || !strings.Contains(text, "退出码 0") || !strings.Contains(text, "12345") {
			t.Fatalf("批准后未取得原命令的执行结果: %s", text)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("批准后未收到执行结果")
	}
}

func TestRunShellDetach(t *testing.T) {
	tool := registeredShell(t)
	events := make(chan event.Event, 1)
	detach := make(chan struct{})
	ctx := executor.WithDetachSignal(t.Context(), detach)
	ctx = executor.WithTaskNotify(ctx, func(_ context.Context, e event.Event) { events <- e })
	close(detach)
	command := `printf '开头'; printf '长%.0s' {1..20000}; printf '结尾'`
	if runtime.GOOS == "windows" {
		command = "Write-Output ('开头' + '长' * 20000 + '结尾')"
	}
	got := shellCall(t, ctx, tool, command, "")
	if got.IsError || !strings.Contains(got.Content, "running") {
		t.Fatalf("未转入后台: %s", got.Content)
	}
	select {
	case e := <-events:
		text := e.Message.Content[0].(fantasy.TextPart).Text
		if e.Type != event.ToolCompleted || !strings.Contains(text, "开头") || !strings.Contains(text, "结尾") ||
			!strings.Contains(text, "截断") || utf8.RuneCountInString(text) > 10000 {
			t.Fatalf("后台结果异常，长度 %d，开头 %.200s", len(text), text)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("未收到后台结果")
	}
}

func TestRunShellCancel(t *testing.T) {
	tool := registeredShell(t)
	events := make(chan event.Event, 1)
	signal := make(chan struct{})
	ctx := executor.WithDetachSignal(t.Context(), signal)
	ctx = executor.WithTaskNotify(ctx, func(_ context.Context, e event.Event) { events <- e })
	close(signal)
	command := "echo started > ready; sleep 30"
	if runtime.GOOS == "windows" {
		command = "Set-Content -LiteralPath ready -Value started; Start-Sleep -Seconds 30"
	}
	got := shellCall(t, ctx, tool, command, "")
	var receipt struct{ TaskID, Status string }
	if json.Unmarshal([]byte(got.Content), &receipt) != nil || receipt.Status != "running" {
		t.Fatalf("未启动后台任务: %s", got.Content)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join("workspace", "ready")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			_ = executor.GlobalToolTaskManager.Cancel(receipt.TaskID)
			t.Fatal("命令没有在工作目录中启动")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := executor.GlobalToolTaskManager.Cancel(receipt.TaskID); err != nil {
		t.Fatal(err)
	}
	select {
	case e := <-events:
		text := e.Message.Content[0].(fantasy.TextPart).Text
		if !strings.Contains(text, "cancelled") || !strings.Contains(text, receipt.TaskID) {
			t.Fatalf("取消结果不正确: %s", text)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("取消后命令未及时退出")
	}
}
