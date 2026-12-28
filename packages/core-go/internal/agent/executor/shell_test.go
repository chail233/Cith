package executor

import (
	"testing"

	"charm.land/fantasy"
)

func TestShellPolicy(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, tc := range []struct {
		name  string
		input string
		want  Decision
	}{
		{"未命中规则默认放行", `{"command":"cith_unknown_tool"}`, Allow},
		{"指定启动目录", `{"command":"git status","cwd":"."}`, Allow},
		{"需要审批", `{"command":"node --eval 'console.log(1)'"}`, Ask},
		{"禁止操作", `{"command":"git reset --hard"}`, Deny},
		{"非法参数", `{"command":`, Deny},
		{"空命令", `{"command":"  "}`, Deny},
		{"工作目录越界", `{"command":"git status","cwd":"../outside"}`, Deny},
	} {
		t.Run(tc.name, func(t *testing.T) {
			call := fantasy.ToolCall{Name: "run_shell", Input: tc.input}
			if got := review(call, PolicyShell); got != tc.want {
				t.Fatalf("审查结果为 %v，期望 %v", got, tc.want)
			}
		})
	}
}
