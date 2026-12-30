package mcp

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chail233/Cith/packages/core-go/internal/config"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestListServers(t *testing.T) {
	manager := NewMCPManager(NewClient())
	defer manager.Close()
	loadConfig(t,
		config.MCPServerConfig{Name: "off", Disabled: true},
		config.MCPServerConfig{Name: " "},
		config.MCPServerConfig{Name: " docs ", Description: "项目文档"},
		config.MCPServerConfig{Name: "docs", Description: "重复配置"},
		config.MCPServerConfig{Name: "search"},
	)
	got := manager.ListServers()
	if len(got) != 2 || got[0].Name != "docs" || got[0].Description != "项目文档" || got[1].Name != "search" {
		t.Fatalf("MCP 服务列表错误：%+v", got)
	}
	loadConfig(t)
	if len(manager.ListServers()) != 0 {
		t.Fatal("重载配置后不应保留已移除的服务")
	}
}

func TestMCPManager(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	first := testServer("first")
	first.AddTool(&sdk.Tool{
		Name: "lookup.issue", Description: "查看工单",
		InputSchema: map[string]any{
			"type": "object", "properties": map[string]any{"id": map[string]any{"type": "integer"}},
			"required": []string{"id"}, "additionalProperties": false,
		},
	}, func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "工单"}}}, nil
	})
	a, b := serveMCP(t, first), serveMCP(t, testServer("second"))
	a.Name, b.Name = "github", "gitlab"
	loadConfig(t, a, b)
	manager := NewMCPManager(NewClient())
	defer manager.Close()
	tools, err := manager.ListTools(ctx)
	if err != nil || len(tools) != 5 {
		t.Fatalf("工具列表不完整：%v %v", tools, err)
	}
	matches, err := manager.SearchTools(ctx, "  GITHUB_Ech  ")
	if err != nil || len(matches) != 1 || matches[0].Name != "mcp_github_echo" {
		t.Fatalf("处理后的名称匹配失败：%v %v", matches, err)
	}
	// 搜索结果只过滤展示，其他服务的工具仍然可以调用。
	for name, want := range map[string]string{"mcp_github_echo": "first/你好", "mcp_gitlab_echo": "second/你好"} {
		res, err := manager.CallTool(ctx, name, map[string]any{"text": "你好"})
		if err != nil || res.Content[0].(*sdk.TextContent).Text != want || res.StructuredContent == nil {
			t.Fatalf("工具 %s 调用错误：%v %v", name, res, err)
		}
	}
	matches, err = manager.SearchTools(ctx, "lookup_issue")
	if err != nil || len(matches) != 1 || matches[0].Description != "查看工单" {
		t.Fatalf("特殊字符处理失败：%v %v", matches, err)
	}
	schema, err := json.Marshal(matches[0].InputSchema)
	if err != nil || !strings.Contains(string(schema), `"additionalProperties":false`) ||
		!strings.Contains(string(schema), `"required":["id"]`) {
		t.Fatalf("参数定义丢失：%s", schema)
	}
	if res, err := manager.CallTool(ctx, matches[0].Name, map[string]any{"id": 42}); err != nil || res.IsError {
		t.Fatalf("未按原始工具名调用：%v %v", res, err)
	}
	if res, err := manager.CallTool(ctx, "mcp_gitlab_fail", nil); err != nil || !res.IsError {
		t.Fatalf("未保留 MCP 工具错误：%v %v", res, err)
	}
	if _, err := manager.CallTool(ctx, "echo", nil); err == nil {
		t.Fatal("不应按原始工具名猜测服务")
	}
	var wg sync.WaitGroup
	for _, source := range []string{"github", "gitlab"} {
		wg.Go(func() {
			found, err := manager.SearchTools(ctx, source+"_echo")
			if err != nil || len(found) != 1 || found[0].Source != source {
				t.Errorf("并发搜索结果错误：%v %v", found, err)
				return
			}
			if _, err := manager.CallTool(ctx, found[0].Name, nil); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	first.RemoveTools("echo")
	if tools, err := manager.SearchTools(ctx, "echo"); err != nil || len(tools) != 1 || tools[0].Source != "gitlab" {
		t.Fatalf("应移除已下线的工具：%v %v", tools, err)
	}
	loadConfig(t, b)
	if tools, err := manager.SearchTools(ctx, ""); err != nil || len(tools) != 2 {
		t.Fatalf("空关键词应返回刷新后的全部工具：%v %v", tools, err)
	}
	if _, err := manager.CallTool(ctx, "mcp_github_echo", nil); err == nil {
		t.Fatal("服务移除后不应保留旧路由")
	}
	if err := manager.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.SearchTools(ctx, "echo"); err == nil {
		t.Fatal("管理器关闭后不应重新连接")
	}
	if _, err := manager.CallTool(ctx, "mcp_gitlab_echo", nil); err == nil {
		t.Fatal("管理器关闭后不应继续调用工具")
	}
}

func TestToolNames(t *testing.T) {
	valid := regexp.MustCompile(`^mcp_[a-zA-Z0-9_-]{1,60}$`)
	seen := make(map[string]bool)
	for _, pair := range [][2]string{
		{"a_b", "c"}, {"a", "b_c"}, {"a.b", "c"}, {"a/b", "c"},
		{"中文", "搜索"}, {"中文", "查询"},
		{strings.Repeat("x", 80), "a"}, {strings.Repeat("x", 80), "b"},
		{"github", strings.Repeat("z", 80) + "a"}, {"github", strings.Repeat("z", 80) + "b"},
	} {
		name := toolName(pair[0], pair[1])
		if !valid.MatchString(name) || seen[name] || name != toolName(pair[0], pair[1]) {
			t.Fatalf("无效、重复或不稳定的工具名 %q", name)
		}
		seen[name] = true
	}
}
