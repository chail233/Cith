package tools

import (
	"context"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/agent/executor"
	"github.com/chail233/Cith/packages/core-go/internal/vision"
)

type viewImageInput struct {
	Path     string `json:"path" description:"本会话图片段的 media.localPath"`
	Question string `json:"question,omitempty" description:"希望从图片中识别的内容或要回答的问题"`
}

func NewViewImageTool(space adapter.Space) fantasy.AgentTool {
	return fantasy.NewParallelAgentTool("view_image", "按需查看本会话的图片，多张图片可并行查看。",
		func(ctx context.Context, input viewImageInput, _ fantasy.ToolCall) (fantasy.ToolResponse, error) {
			data, err := vision.Read(space, input.Path)
			if err != nil {
				return fantasy.NewTextErrorResponse("图片不可用，请提供当前会话图片的 media.localPath"), nil
			}
			resp := vision.View(ctx, executor.ToolContextFrom(ctx).SessionID, data, input.Question)
			if len(resp.Data) > 0 {
				resp.Content = "图片来源：" + input.Path
			}
			return resp, nil
		})
}
