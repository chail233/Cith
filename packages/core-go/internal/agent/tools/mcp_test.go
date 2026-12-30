package tools

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"charm.land/fantasy"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPToolInputs(t *testing.T) {
	if info := NewSearchTools().Info(); len(info.Required) != 0 || info.Parameters["query"] == nil {
		t.Fatalf("query 应为可选参数：%+v", info)
	}
	tool := NewUseTool()
	info := tool.Info()
	args, _ := json.Marshal(info.Parameters["arguments"])
	if !slices.Equal(info.Required, []string{"name"}) || !bytes.Contains(args, []byte(`"type":"object"`)) ||
		bytes.Contains(args, []byte(`"*"`)) {
		t.Fatalf("arguments 应为开放的可选对象：%+v", info)
	}
	for _, input := range []string{`{"name":"  "}`, `{"name":"echo","arguments":[]}`, `{"name":"echo","arguments":"{}"}`} {
		res, err := tool.Run(t.Context(), fantasy.ToolCall{Name: "use_tool", Input: input})
		if err != nil || !res.IsError {
			t.Errorf("非法参数未返回错误回执：%s，%+v，%v", input, res, err)
		}
	}
}

func TestMCPResponse(t *testing.T) {
	failed, err := mcpResponse(&sdk.CallToolResult{
		IsError: true,
		Content: []sdk.Content{&sdk.TextContent{Text: "参数无效"}},
	})
	if err != nil || !failed.IsError || failed.Content != "参数无效" {
		t.Fatalf("未保留工具错误：%+v %v", failed, err)
	}
	got, err := mcpResponse(&sdk.CallToolResult{
		Content: []sdk.Content{
			&sdk.TextContent{Text: `{"page":42}`},
			&sdk.ImageContent{MIMEType: "image/png", Data: []byte{1, 2}},
		},
		StructuredContent: map[string]any{"page": 42},
	})
	if err != nil || got.IsError || got.MediaType != "image/png" || !bytes.Equal(got.Data, []byte{1, 2}) ||
		strings.Count(got.Content, `{"page":42}`) != 1 {
		t.Fatalf("媒体或结构化结果错误：%+v %v", got, err)
	}
}
