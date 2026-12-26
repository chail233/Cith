package agent

import (
	"context"
	"time"

	"charm.land/fantasy"
)

func Run(ctx context.Context, agent fantasy.Agent, turn Turn) (*fantasy.AgentResult, error) {
	tools := buildTools(&turn)
	return agent.Stream(ctx, fantasy.AgentStreamCall{
		Messages: turn.Session.Messages,

		// 重试与模型选择
		OnRetry: func(err *fantasy.ProviderError, delay time.Duration) {
			// TODO: 记录重试原因和等待时间。
		},
		OnAuthRefresh: func(ctx context.Context, err *fantasy.ProviderError) error {
			// TODO: 刷新凭证，只有刷新成功后才返回 nil。
			return err
		},
		ModelProvider: nil, // TODO: 刷新凭证后提供新模型，当前沿用本步模型。

		// 步骤控制
		StopWhen: nil, // TODO: 自定义循环终止条件。
		PrepareStep: func(ctx context.Context, opts fantasy.PrepareStepFunctionOptions) (context.Context, fantasy.PrepareStepResult, error) {
			// TODO: 在模型请求前调整上下文和可用工具。
			return ctx, fantasy.PrepareStepResult{
				Tools: tools,
			}, nil
		},
		RepairToolCall: nil, // TODO: 自定义工具调用修复，当前保留默认 JSON 修复。

		// Agent 生命周期
		OnAgentStart: func() {
			// TODO: 标记任务开始。
		},
		OnAgentFinish: func(result *fantasy.AgentResult) error {
			// TODO: 更新任务完成状态。
			return nil
		},
		OnStepStart: func(step int) error {
			// TODO: 更新当前执行步骤。
			return nil
		},
		OnStepFinish: func(step fantasy.StepResult) error {
			// TODO: 保存本步消息并统计用量。
			return nil
		},
		OnFinish: func(result *fantasy.AgentResult) {
			// TODO: 汇总本轮执行结果。
		},
		OnError: func(err error) {
			// TODO: 处理流式调用错误。
		},

		// 流事件
		OnChunk: func(part fantasy.StreamPart) error {
			// TODO: 处理原始流事件。
			return nil
		},
		OnWarnings: func(warnings []fantasy.CallWarning) error {
			// TODO: 记录模型调用警告。
			return nil
		},
		OnTextStart: func(id string) error {
			// TODO: 开始接收文本块。
			return nil
		},
		OnTextDelta: func(id, text string) error {
			// TODO: 处理增量文本。
			return nil
		},
		OnTextEnd: func(id string) error {
			// TODO: 结束当前文本块。
			return nil
		},
		OnReasoningStart: func(id string, reasoning fantasy.ReasoningContent) error {
			// TODO: 标记推理开始。
			return nil
		},
		OnReasoningDelta: func(id, text string) error {
			// TODO: 更新推理进度。
			return nil
		},
		OnReasoningEnd: func(id string, reasoning fantasy.ReasoningContent) error {
			// TODO: 标记推理结束。
			return nil
		},

		// 工具调用
		OnToolInputStart: func(id, toolName string) error {
			// TODO: 标记工具参数生成开始。
			return nil
		},
		OnToolInputDelta: func(id, delta string) error {
			// TODO: 处理工具参数片段。
			return nil
		},
		OnToolInputEnd: func(id string) error {
			// TODO: 标记工具参数生成结束。
			return nil
		},
		OnToolCall: func(call fantasy.ToolCallContent) error {
			// TODO: 记录工具调用。
			return nil
		},
		OnToolResult: func(result fantasy.ToolResultContent) error {
			// TODO: 记录工具执行结果。
			return nil
		},
		OnSource: func(source fantasy.SourceContent) error {
			// TODO: 处理引用来源。
			return nil
		},
		OnStreamFinish: func(usage fantasy.Usage, reason fantasy.FinishReason, metadata fantasy.ProviderMetadata) error {
			// TODO: 记录本次响应流的用量和结束原因。
			return nil
		},
	})
}
