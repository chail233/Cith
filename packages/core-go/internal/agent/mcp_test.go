package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/config"
	"github.com/chail233/Cith/packages/core-go/internal/event"
	"github.com/chail233/Cith/packages/core-go/internal/mcp"
	"github.com/chail233/Cith/packages/core-go/internal/session"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPTools(t *testing.T) {
	setupToolManager(t)
	t.Chdir(t.TempDir())
	server := sdk.NewServer(&sdk.Implementation{Name: "docs", Version: "1"}, nil)
	server.AddTool(&sdk.Tool{
		Name: "find", Description: "查找文档",
		InputSchema: map[string]any{
			"type": "object", "properties": map[string]any{"id": map[string]any{"type": "integer"}},
			"required": []string{"id"},
		},
	}, func(_ context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		var args struct{ ID int64 }
		if err := json.Unmarshal(req.Params.Arguments, &args); err != nil || args.ID != 9007199254740993 {
			t.Errorf("调用参数错误：%s", req.Params.Arguments)
		}
		return &sdk.CallToolResult{
			Content: []sdk.Content{
				&sdk.TextContent{Text: "找到文档"},
				&sdk.ImageContent{MIMEType: "image/png", Data: []byte("preview")},
			},
			StructuredContent: map[string]any{"title": "使用指南"},
		}, nil
	})
	var connected atomic.Bool
	handler := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		connected.Store(true)
		handler.ServeHTTP(w, r)
	}))
	defer ts.Close()
	cfg := fmt.Sprintf(`{"onebot":{"owner":["42"],"targetUserId":[]},
		"providers":{"test":{"type":"openai","apiKey":"test-key"}},
		"models":{"chat":{"provider":"test","model":"test"}},
		"mcpServers":[{"name":"docs","description":"查询项目文档","transport":"http","url":%q,
			"headers":{"Authorization":"Bearer private-key"}},{"name":"hidden-server","disabled":true}]}`, ts.URL)
	if err := os.WriteFile("test.json", []byte(cfg), 0o600); err != nil || config.LoadConfig("test.json") == nil {
		t.Fatal("加载测试配置失败", err)
	}
	old := mcp.GlobalMCPManager
	mcp.GlobalMCPManager = mcp.NewMCPManager(mcp.NewClient())
	defer func() {
		mcp.GlobalMCPManager.Close()
		mcp.GlobalMCPManager = old
	}()

	s := session.NewSession(adapter.Space{ID: "42"}, &testAdapter{})
	step := 0
	s.Agent = fantasy.NewAgent(testModel{stream: func(call fantasy.Call) fantasy.StreamResponse {
		step++
		var name, input string
		switch step {
		case 1:
			if connected.Load() {
				t.Fatal("构建系统提示词时不应连接 MCP 服务")
			}
			msg := call.Prompt[0]
			text, ok := msg.Content[0].(fantasy.TextPart)
			if msg.Role != fantasy.MessageRoleSystem || !ok || !strings.Contains(text.Text, `"name":"docs"`) ||
				!strings.Contains(text.Text, "查询项目文档") {
				t.Fatal("系统提示词缺少 MCP 服务名称或描述")
			}
			for _, value := range []string{"hidden-server", "private-key", ts.URL, "mcp_docs_find"} {
				if strings.Contains(text.Text, value) {
					t.Fatalf("系统提示词包含不应暴露的内容 %q", value)
				}
			}
			var names []string
			for _, tool := range call.Tools {
				names = append(names, tool.GetName())
			}
			if !slices.Contains(names, "search_tools") || !slices.Contains(names, "use_tool") || slices.Contains(names, "mcp_docs_find") {
				t.Fatalf("常驻工具注册错误：%v", names)
			}
			name, input = "search_tools", `{"query":"FIND"}`
		case 2:
			var found []mcp.ToolSchema
			text := mcpReceipt(t, call, "search_tools")
			if err := json.Unmarshal([]byte(text), &found); err != nil || len(found) != 1 ||
				found[0].Name != "mcp_docs_find" || !strings.Contains(text, `"required":["id"]`) {
				t.Fatalf("未发现工具名称和完整参数定义：%s", text)
			}
			name, input = "use_tool", fmt.Sprintf(`{"name":%q,"arguments":{"id":9007199254740993}}`, found[0].Name)
		case 3:
			text := mcpReceipt(t, call, "use_tool")
			if !strings.Contains(text, "找到文档") || !strings.Contains(text, "使用指南") || !strings.Contains(text, "未配置识图能力") {
				t.Fatalf("MCP 结果不完整：%s", text)
			}
			name, input = "finish_turn", "{}"
		default:
			t.Fatal("出现额外模型请求")
		}
		return slices.Values([]fantasy.StreamPart{
			{Type: fantasy.StreamPartTypeToolCall, ID: name, ToolCallName: name, ToolCallInput: input},
			{Type: fantasy.StreamPartTypeFinish, FinishReason: fantasy.FinishReasonToolCalls},
		})
	}})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if _, err := Dispatch(ctx, s, event.Event{Type: event.Scheduled, Wake: true, Message: fantasy.NewUserMessage("查找文档")}); err != nil || step != 3 {
		t.Fatalf("MCP 调用链未完成，步骤 %d，错误 %v", step, err)
	}
}

func mcpReceipt(t *testing.T, call fantasy.Call, id string) string {
	t.Helper()
	last := call.Prompt[len(call.Prompt)-1]
	part, ok := fantasy.AsMessagePart[fantasy.ToolResultPart](last.Content[0])
	if !ok || part.ToolCallID != id {
		t.Fatalf("缺少配对的 %s 回执：%+v", id, last)
	}
	text, ok := fantasy.AsToolResultOutputType[fantasy.ToolResultOutputContentText](part.Output)
	if !ok {
		t.Fatalf("%s 回执错误：%+v", id, part.Output)
	}
	return text.Text
}
