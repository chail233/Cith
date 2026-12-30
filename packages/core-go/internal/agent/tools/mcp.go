package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/agent/executor"
	"github.com/chail233/Cith/packages/core-go/internal/mcp"
	"github.com/chail233/Cith/packages/core-go/internal/vision"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type searchToolsInput struct {
	Query string `json:"query,omitempty" description:"工具名或服务名关键词，留空返回全部工具"`
}

func NewSearchTools() fantasy.AgentTool {
	return fantasy.NewParallelAgentTool("search_tools",
		"按名称搜索 MCP 工具，返回名称、来源、描述和参数定义。拿到结果后再用 use_tool 调用。",
		func(ctx context.Context, input searchToolsInput, _ fantasy.ToolCall) (fantasy.ToolResponse, error) {
			tools, err := mcp.GlobalMCPManager.SearchTools(ctx, input.Query)
			if err != nil {
				return fantasy.NewTextErrorResponse("查询 MCP 工具失败，请检查服务配置和连接"), nil
			}
			data, err := json.Marshal(tools)
			if err != nil {
				return fantasy.ToolResponse{}, err
			}
			return fantasy.NewTextResponse(string(data)), nil
		})
}

type useToolInput struct {
	Name      string       `json:"name" description:"search_tools 返回的完整工具名"`
	Arguments mcpArguments `json:"arguments,omitempty" description:"符合该工具 inputSchema 的 JSON 对象，无参数时可省略"`
}

// 用开放对象避免 Fantasy 为 map 生成字面量 "*" 字段，并保留大整数参数的精度。
type mcpArguments struct {
	values map[string]any
}

func (a *mcpArguments) UnmarshalJSON(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	return decoder.Decode(&a.values)
}

func NewUseTool() fantasy.AgentTool {
	return fantasy.NewParallelAgentTool("use_tool",
		"调用已发现的 MCP 工具。若任务已转入后台，请等待结果通知，不要重复调用。",
		func(ctx context.Context, input useToolInput, _ fantasy.ToolCall) (fantasy.ToolResponse, error) {
			name := strings.TrimSpace(input.Name)
			if name == "" {
				return fantasy.NewTextErrorResponse("请填写 search_tools 返回的工具名"), nil
			}
			result, err := mcp.GlobalMCPManager.CallTool(ctx, name, input.Arguments.values)
			if err != nil {
				// 连接错误可能包含服务地址或凭证，不直接交给模型。
				return fantasy.NewTextErrorResponse("调用 MCP 工具失败，请通过 search_tools 核对工具名和参数"), nil
			}
			resp, err := mcpResponse(result)
			if err != nil || !strings.HasPrefix(resp.MediaType, "image/") {
				return resp, err
			}
			image := vision.View(ctx, executor.ToolContextFrom(ctx).SessionID, resp.Data, "")
			image.Content = strings.TrimSpace(resp.Content + "\n" + image.Content)
			// 图片不可读时仍保留 MCP 返回的有效文本。
			if image.IsError && resp.Content != "" {
				return fantasy.NewTextResponse(image.Content), nil
			}
			return image, nil
		})
}

func mcpResponse(result *sdk.CallToolResult) (fantasy.ToolResponse, error) {
	if result.NeedsInput() {
		return fantasy.NewTextErrorResponse("该 MCP 工具需要追加输入，当前不支持交互式调用"), nil
	}
	var parts []string
	response := fantasy.NewTextResponse("")
	// 一条 Fantasy 回执只能携带一个媒体附件。
	attach := func(data []byte, mime string) {
		if len(response.Data) != 0 {
			parts = append(parts, "已省略额外附件："+mime)
			return
		}
		response = fantasy.NewMediaResponse(data, mime)
	}
	for _, content := range result.Content {
		switch item := content.(type) {
		case *sdk.TextContent:
			parts = append(parts, item.Text)
		case *sdk.ImageContent:
			attach(item.Data, item.MIMEType)
		case *sdk.AudioContent:
			attach(item.Data, item.MIMEType)
		case *sdk.ResourceLink:
			parts = append(parts, item.Name+" "+item.URI)
		case *sdk.EmbeddedResource:
			if r := item.Resource; r != nil {
				parts = append(parts, r.URI, r.Text)
				if len(r.Blob) > 0 {
					attach(r.Blob, r.MIMEType)
				}
			}
		}
	}
	if result.StructuredContent != nil {
		data, err := json.Marshal(result.StructuredContent)
		if err != nil {
			return fantasy.ToolResponse{}, err
		}
		if len(parts) != 1 || parts[0] != string(data) {
			parts = append(parts, string(data))
		}
	}
	response.Content = strings.Join(parts, "\n")
	if result.IsError {
		if response.Content == "" {
			response.Content = "MCP 工具执行失败"
		}
		return fantasy.NewTextErrorResponse(response.Content), nil
	}
	return response, nil
}
