package agent

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/agent/executor"
	"github.com/chail233/Cith/packages/core-go/internal/event"
	"github.com/chail233/Cith/packages/core-go/internal/notes"
	"github.com/chail233/Cith/packages/core-go/internal/session"
	"github.com/chail233/Cith/packages/core-go/internal/usage"
)

// Dispatch 向会话投递事件。仅记录或排队时返回 nil, nil。
func Dispatch(ctx context.Context, s *session.Session, e event.Event) (*fantasy.AgentResult, error) {
	if !s.ReceiveEvent(e) {
		return nil, nil
	}
	if err := ctx.Err(); err != nil {
		s.AbortRun()
		return nil, err
	}
	if s.Adapter == nil {
		s.AbortRun()
		return nil, fmt.Errorf("会话 %s 未绑定适配器", s.ID)
	}
	if s.Agent == nil {
		a, err := NewAgent()
		if err != nil {
			s.AbortRun()
			return nil, fmt.Errorf("创建 Agent 失败: %w", err)
		}
		s.Agent = a
	}

	// 同一轮续跑沿用唤醒事件的调用者身份。
	ctx = executor.WithToolContext(ctx, executor.ToolContext{
		UserID:     e.UserID,
		SenderName: e.SenderName,
		IsAdmin:    e.IsAdmin,
		SessionID:  s.ID,
	})
	ctx = executor.WithTaskNotify(ctx, func(e event.Event) {
		parent := s.Lifetime()
		if parent.Err() != nil {
			e.Wake = false
		}
		if _, err := Dispatch(parent, s, e); err != nil && parent.Err() == nil {
			slog.Error("处理后台工具事件失败", "会话", s.ID, "错误", err)
		}
	})
	ctx = executor.WithApprovalRequest(ctx, func(req executor.ApprovalRequest) error {
		text := fmt.Sprintf("有一项工具调用等待管理员审批，%s 前有效。\n任务 ID：%s\n查看详情（仅私聊返回）：#do-pending %s\n批准：#do-yes %s\n拒绝：#do-no %s",
			req.ExpiresAt.Format("15:04:05"), req.TaskID, req.TaskID, req.TaskID, req.TaskID)
		return s.Adapter.SendReply(s.Space, []adapter.MessageSegment{{Type: "text", Data: map[string]any{"text": text}}})
	})
	result, err := run(ctx, s)
	if err != nil {
		s.AbortRun()
	}
	return result, err
}

func run(ctx context.Context, s *session.Session) (*fantasy.AgentResult, error) {
	s.MsgCountWithoutReply.Store(0)
	view := notes.GlobalManager.Snapshot()
	prompt, err := buildSystemPrompt(view)
	if err != nil {
		return nil, err
	}
	tools := buildTools(s)
	var request usage.Request
	var needReply bool
	var detachSignal <-chan struct{}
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
				step.Messages, needReply, detachSignal = buildMessages(prompt, s)
			}
			choice := fantasy.ToolChoiceRequired
			if needReply {
				choice = fantasy.SpecificToolChoice("send_message")
			}
			step.ToolChoice = &choice
			return executor.WithDetachSignal(ctx, detachSignal), step, nil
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
		OnStepStart: func(_ int) error {
			request = usage.Start(s.ID, usage.Chat)
			return nil
		},
		OnStepFinish: func(step fantasy.StepResult) error {
			// 整步写入，保留工具调用与回执的配对顺序。
			s.AppendMessage(step.Messages...)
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
				s.MarkReplied()
			}
			return nil
		},
		OnSource: func(source fantasy.SourceContent) error {
			// TODO: 处理引用来源。
			return nil
		},
		OnStreamFinish: func(u fantasy.Usage, _ fantasy.FinishReason, _ fantasy.ProviderMetadata) error {
			request.Finish(u)
			return nil
		},
	}

	var result *fantasy.AgentResult
	for s.NextStream() {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		call.Messages, needReply, detachSignal = buildMessages(prompt, s)
		result, err = s.Agent.Stream(ctx, call)
		if err != nil {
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
	s.MaybeSummarize(prompt, buildNotesTool(view))
	return result, nil
}

func buildMessages(prompt string, s *session.Session) ([]fantasy.Message, bool, <-chan struct{}) {
	messages, summary, needReply, detachSignal := s.PrepareMessages()
	return session.WithSystemMessages(prompt, summary, messages), needReply, detachSignal
}
