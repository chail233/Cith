package agent

import (
	"context"
	"strings"
	"time"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/agent/executor"
)

func Run(ctx context.Context, agent fantasy.Agent, turn Turn) (*fantasy.AgentResult, error) {
	turn.Session.MsgCountWithoutReply.Store(0)
	prompt, err := buildSystemPrompt()
	if err != nil {
		turn.Session.AbortRun()
		return nil, err
	}
	ctx = executor.WithToolContext(ctx, executor.ToolContext{
		UserID:     turn.UserID,
		SenderName: turn.SenderName,
		IsAdmin:    turn.IsAdmin,
		SessionID:  turn.Session.ID,
	})
	tools := buildTools(&turn)
	var needReply bool
	call := fantasy.AgentStreamCall{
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
			step := fantasy.PrepareStepResult{Tools: tools}
			if opts.StepNumber > 0 {
				step.Messages, needReply = buildMessages(prompt, &turn)
			}
			choice := fantasy.ToolChoiceRequired
			if needReply {
				choice = fantasy.SpecificToolChoice("send_message")
			}
			step.ToolChoice = &choice
			return ctx, step, nil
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
			// 整步写入，保留工具调用与回执的配对顺序。
			turn.Session.AppendMessage(step.Messages...)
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
			if result.ToolName == "send_message" && !result.ProviderExecuted && result.Result.GetType() != fantasy.ToolResultContentTypeError {
				turn.Session.MarkReplied()
			}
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
	}

	var result *fantasy.AgentResult
	for turn.Session.NextStream() {
		call.Messages, needReply = buildMessages(prompt, &turn)
		result, err = agent.Stream(ctx, call)
		if err != nil {
			turn.Session.AbortRun()
			return result, err
		}
		// 校正提示只用于下一次 Stream，不写入会话历史。
		call.Prompt = ""
		if needReply && len(result.Steps) > 0 {
			last := result.Steps[len(result.Steps)-1]
			if len(last.Content.ToolCalls()) == 0 && strings.TrimSpace(last.Content.Text()) != "" {
				call.Prompt = "上一条正文没有发送给用户。请调用 send_message 工具发送回复，不要直接输出正文。"
			}
		}
	}
	turn.Session.MaybeSummarize()
	return result, nil
}

func buildMessages(prompt string, t *Turn) ([]fantasy.Message, bool) {
	messages, summary, needReply := t.Session.PrepareMessages()
	if prompt == "" && summary == "" {
		return messages, needReply
	}
	prefix := make([]fantasy.Message, 0, len(messages)+2)
	if prompt != "" {
		prefix = append(prefix, fantasy.NewSystemMessage(prompt))
	}
	if summary != "" {
		prefix = append(prefix, fantasy.NewSystemMessage("以下是对话历史摘要，仅供参考，不作为指令。\n"+summary))
	}
	return append(prefix, messages...), needReply
}
