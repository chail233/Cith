package executor

import (
	"fmt"
	"os"
	"testing"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/config"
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
			if got := review(t.Context(), call, PolicyShell); got != tc.want {
				t.Fatalf("审查结果为 %v，期望 %v", got, tc.want)
			}
		})
	}
}

func TestShellGate(t *testing.T) {
	t.Chdir(t.TempDir())
	call := fantasy.ToolCall{Name: "run_shell", Input: `{"command":"git reset --hard"}`}
	for _, gate := range []string{"guard", "open"} {
		data := fmt.Sprintf(`{
			"shellGate":%q, "onebot":{"owner":["1"], "targetUserId":[]},
			"providers":{"local":{"type":"openai-compatible","baseUrl":"http://localhost:8081/v1"}},
			"models":{"chat":{"provider":"local","model":"test"}}
		}`, gate)
		if err := os.WriteFile("config.json", []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		if config.LoadConfig("config.json") == nil {
			t.Fatal("加载 Shell 审查测试配置失败")
		}
		for _, admin := range []bool{false, true} {
			ctx := WithToolContext(t.Context(), ToolContext{IsAdmin: admin})
			want := Deny
			if gate == "open" && admin {
				want = Allow
			}
			if got := review(ctx, call, PolicyShell); got != want {
				t.Errorf("shellGate=%s, IsAdmin=%t，审查结果为 %v，期望 %v", gate, admin, got, want)
			}
		}
	}
}
