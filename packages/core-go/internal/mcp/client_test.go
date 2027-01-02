package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chail233/Cith/packages/core-go/internal/config"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func loadConfig(t *testing.T, servers ...config.MCPServerConfig) {
	t.Helper()
	data, err := json.Marshal(map[string]any{
		"onebot":     map[string]any{"owner": []string{"42"}, "targetUserId": []string{}},
		"mcpServers": servers,
		"providers":  map[string]config.ProviderConfig{"test": {Type: "openai", APIKey: "test-key"}},
		"models":     map[string]config.ModelConfig{"chat": {Provider: "test", Model: "test"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, data, 0o600); err != nil || config.LoadConfig(path) == nil {
		t.Fatal("加载测试配置失败", err)
	}
}

func testServer(name string) *sdk.Server {
	s := sdk.NewServer(&sdk.Implementation{Name: name, Version: "1"}, &sdk.ServerOptions{PageSize: 1})
	schema := map[string]any{"type": "object"}
	s.AddTool(&sdk.Tool{Name: "echo", Description: "回显参数", InputSchema: schema},
		func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			var args struct{ Text string }
			if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
				return nil, err
			}
			return &sdk.CallToolResult{
				Content:           []sdk.Content{&sdk.TextContent{Text: name + "/" + args.Text}},
				StructuredContent: map[string]any{"server": name},
			}, nil
		})
	s.AddTool(&sdk.Tool{Name: "fail", InputSchema: schema},
		func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			return &sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: "失败"}}}, nil
		})
	return s
}

// 子进程通过标准输入输出提供真实的 MCP 服务。
func TestStdioServer(t *testing.T) {
	name := os.Getenv("CITH_TEST_MCP_NAME")
	if name == "" {
		return
	}
	if err := testServer(name).Run(t.Context(), &sdk.StdioTransport{}); err != nil {
		t.Fatal(err)
	}
}

func TestClient(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	servers := []config.MCPServerConfig{
		{Name: "off", Disabled: true},
		{Name: "invalid", Transport: "stdio"},
		{Name: "local", Command: exe, Args: []string{"-test.run=^TestStdioServer$"}, Env: map[string]string{"CITH_TEST_MCP_NAME": "local"}},
	}
	for _, name := range []string{"sse", "old_sse"} {
		server := testServer(name)
		get := func(*http.Request) *sdk.Server { return server }
		var handler http.Handler = sdk.NewStreamableHTTPHandler(get, nil)
		if name == "old_sse" {
			handler = sdk.NewSSEHandler(get, nil)
		}
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer "+name {
				http.Error(w, "缺少凭证", http.StatusUnauthorized)
				return
			}
			handler.ServeHTTP(w, r)
		}))
		t.Cleanup(ts.Close)
		servers = append(servers, config.MCPServerConfig{Name: name, Transport: name, URL: ts.URL,
			Headers: map[string]string{"Authorization": "Bearer " + name}})
	}
	loadConfig(t, servers...)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	client := NewClient()
	defer client.Close()
	tools, err := client.ListTools(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) != 6 {
		t.Fatalf("应加载三个服务的全部分页工具，实际为 %+v", tools)
	}
	for _, tool := range tools {
		if tool.Name == "echo" && (tool.Description != "回显参数" || tool.InputSchema == nil) {
			t.Fatal("工具描述或参数定义丢失")
		}
	}
	var calls sync.WaitGroup
	for _, name := range []string{"local", "sse", "old_sse", "local"} {
		calls.Go(func() {
			result, err := client.CallTool(ctx, name, "echo", map[string]any{"text": "你好"})
			if err != nil {
				t.Error(err)
				return
			}
			if result.Content[0].(*sdk.TextContent).Text != name+"/你好" || result.StructuredContent.(map[string]any)["server"] != name {
				t.Errorf("同名工具路由或返回内容错误：%+v", result)
			}
		})
	}
	calls.Wait()
	cancelled, stop := context.WithCancel(ctx)
	stop()
	if _, err := client.CallTool(cancelled, "local", "echo", nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("不应执行已取消的调用：%v", err)
	}
	if result, err := client.CallTool(ctx, "local", "fail", nil); err != nil || !result.IsError {
		t.Fatalf("应保留工具返回的错误标记：%v %v", result, err)
	}
	if _, err := client.CallTool(ctx, "off", "echo", nil); err == nil {
		t.Fatal("禁用的服务不应可调用")
	}
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := client.CallTool(ctx, "local", "echo", nil); err == nil {
		t.Fatal("关闭后不应再提供工具")
	}
	if _, err := client.ListTools(ctx); err == nil {
		t.Fatal("关闭后不应重新连接")
	}
}

func TestRejectCrossOrigin(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("不应向其他来源发送请求")
	}))
	defer other.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Write([]byte("event: endpoint\ndata: " + other.URL + "\n\n"))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer server.Close()
	loadConfig(t, config.MCPServerConfig{Name: "remote", Transport: "old_sse", URL: server.URL,
		Headers: map[string]string{"Authorization": "Bearer test"}})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	client := NewClient()
	defer client.Close()
	if _, err := client.ListTools(ctx); err == nil {
		t.Fatal("不应连接跨源消息地址")
	} else if ctx.Err() != nil {
		t.Fatal("应立即拒绝跨源请求")
	}
}

func TestLazyConnect(t *testing.T) {
	client := NewClient()
	defer client.Close()
	loadConfig(t, config.MCPServerConfig{Name: "off", Disabled: true})
	if tools, err := client.ListTools(t.Context()); err != nil || len(tools) != 0 {
		t.Fatal("没有启用的服务时应返回空客户端", err)
	}
	loadConfig(t, config.MCPServerConfig{Name: "bad", Transport: "unknown"})
	if _, err := client.ListTools(t.Context()); err == nil {
		t.Fatal("全部连接失败时应返回错误")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := client.ListTools(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("应尊重调用方取消：%v", err)
	}
}

func serveMCP(t *testing.T, server *sdk.Server) config.MCPServerConfig {
	t.Helper()
	ts := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server {
		return server
	}, nil))
	t.Cleanup(ts.Close)
	return config.MCPServerConfig{Name: "remote", Transport: "http", URL: ts.URL}
}

func TestListToolsRefresh(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	first := testServer("first")
	server := serveMCP(t, first)
	replacement := serveMCP(t, testServer("second"))
	loadConfig(t)
	client := NewClient()
	defer client.Close()
	check := func(n int) {
		t.Helper()
		tools, err := client.ListTools(ctx)
		if err != nil || len(tools) != n {
			t.Fatalf("期望 %d 个工具，实际为 %+v，错误 %v", n, tools, err)
		}
	}
	loadConfig(t, server)
	check(2)
	first.RemoveTools("fail")
	check(1)
	loadConfig(t, replacement)
	check(2)
	result, err := client.CallTool(ctx, server.Name, "echo", nil)
	if err != nil || result.Content[0].(*sdk.TextContent).Text != "second/" {
		t.Fatalf("修改地址后未切换服务：%v %v", result, err)
	}
	replacement.Disabled = true
	loadConfig(t, replacement)
	check(0)
	if _, err := client.CallTool(ctx, server.Name, "echo", nil); err == nil {
		t.Fatal("禁用的服务不应再接受调用")
	}
	loadConfig(t, server)
	check(1)
	loadConfig(t)
	check(0)
	if _, err := client.CallTool(ctx, server.Name, "echo", nil); err == nil {
		t.Fatal("移除的服务不应再接受调用")
	}
}

func TestListToolsRetry(t *testing.T) {
	server := testServer("retry")
	var handshakes atomic.Int32
	var fail atomic.Bool
	server.AddReceivingMiddleware(func(next sdk.MethodHandler) sdk.MethodHandler {
		return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
			switch method {
			case "server/discover", "initialize":
				handshakes.Add(1)
			case "tools/list":
				if fail.Swap(false) {
					return nil, errors.New("暂时不可用")
				}
			}
			return next(ctx, method, req)
		}
	})
	cfg := serveMCP(t, server)
	loadConfig(t, cfg)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	client := NewClient()
	defer client.Close()
	if handshakes.Load() != 0 {
		t.Fatal("创建客户端时不应发起握手")
	}
	if _, err := client.ListTools(ctx); err != nil {
		t.Fatal(err)
	}
	initial := handshakes.Load()
	loadConfig(t, cfg)
	if tools, err := client.ListTools(ctx); err != nil || len(tools) != 2 || initial == 0 || handshakes.Load() != initial {
		t.Fatalf("配置未变时应复用连接，握手次数 %d -> %d，错误 %v", initial, handshakes.Load(), err)
	}
	fail.Store(true)
	if _, err := client.ListTools(ctx); err == nil {
		t.Fatal("唯一服务查询失败应返回错误")
	}
	if tools, err := client.ListTools(ctx); err != nil || len(tools) != 2 || handshakes.Load() == initial {
		t.Fatalf("下次刷新应重新连接并恢复工具列表：%v %v", tools, err)
	}
}

func TestRemoveDuringCall(t *testing.T) {
	server := testServer("busy")
	started, finish := make(chan struct{}), make(chan struct{})
	server.AddTool(&sdk.Tool{Name: "wait", InputSchema: map[string]any{"type": "object"}},
		func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			close(started)
			select {
			case <-finish:
				return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "完成"}}}, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		})
	loadConfig(t, serveMCP(t, server))
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	client := NewClient()
	defer client.Close()
	if _, err := client.ListTools(ctx); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		res, err := client.CallTool(ctx, "remote", "wait", nil)
		if err == nil && (res.IsError || len(res.Content) == 0) {
			err = errors.New("未收到原调用的回执")
		}
		done <- err
	}()
	select {
	case <-started:
	case err := <-done:
		t.Fatal("调用提前结束", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	loadConfig(t)
	tools, err := client.ListTools(ctx)
	close(finish)
	if err != nil || len(tools) != 0 {
		t.Fatal("移除服务后应立即更新列表", err)
	}
	if err := <-done; err != nil {
		t.Fatal("不应中断已开始的调用", err)
	}
}
