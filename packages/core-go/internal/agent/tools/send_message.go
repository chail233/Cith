package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/kaptinlin/jsonschema"
)

type sendMessageInput struct {
	Segments []adapter.MessageSegment `json:"segments"`
}

type sendMessageTool struct {
	fantasy.AgentTool
	adapter adapter.Adapter
}

func (t *sendMessageTool) Info() fantasy.ToolInfo {
	return t.adapter.Capabilities()
}

// NewSendMessageTool 绑定当前会话，消息段定义和校验规则均来自适配器。
func NewSendMessageTool(a adapter.Adapter, space adapter.Space) fantasy.AgentTool {
	info := a.Capabilities()
	validator, schemaErr := compileMessageSchema(info)
	tool := fantasy.NewAgentTool(info.Name, info.Description,
		func(ctx context.Context, input sendMessageInput, call fantasy.ToolCall) (fantasy.ToolResponse, error) {
			if schemaErr != nil {
				return fantasy.ToolResponse{}, fmt.Errorf("编译消息段定义失败: %w", schemaErr)
			}
			// Fantasy 只检查顶层必填字段，用原始 JSON 校验整批消息段后再发送。
			if !validator.ValidateJSON([]byte(call.Input)).IsValid() {
				return fantasy.NewTextErrorResponse("请传入 segments 数组，并检查各段的 type 和 data 是否符合当前通道要求"), nil
			}
			if len(input.Segments) == 0 {
				return fantasy.NewTextResponse("本轮不发言"), nil
			}
			if err := a.SendReply(space, input.Segments); err != nil {
				return fantasy.NewTextErrorResponse("提交消息失败"), nil
			}
			return fantasy.NewTextResponse("消息已提交"), nil
		})
	return &sendMessageTool{AgentTool: tool, adapter: a}
}

func compileMessageSchema(info fantasy.ToolInfo) (*jsonschema.Schema, error) {
	data, err := json.Marshal(map[string]any{
		"type":                 "object",
		"properties":           info.Parameters,
		"required":             info.Required,
		"additionalProperties": false,
	})
	if err != nil {
		return nil, err
	}
	return jsonschema.NewCompiler().Compile(data)
}
