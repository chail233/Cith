package executor

import (
	"context"

	"github.com/chail233/Cith/packages/core-go/internal/event"
)

// ToolContext 保存本次 Run 发起人的身份和会话信息。
type ToolContext struct {
	UserID     string
	SenderName string
	IsAdmin    bool
	SessionID  string
}

type toolContextKey struct{}

func WithToolContext(ctx context.Context, tc ToolContext) context.Context {
	return context.WithValue(ctx, toolContextKey{}, tc)
}

// ToolContextFrom 在未注入工具上下文时返回零值。
func ToolContextFrom(ctx context.Context) ToolContext {
	tc, _ := ctx.Value(toolContextKey{}).(ToolContext)
	return tc
}

type taskNotifyKey struct{}

type TaskNotify func(context.Context, event.Event)

func WithTaskNotify(ctx context.Context, notify TaskNotify) context.Context {
	return context.WithValue(ctx, taskNotifyKey{}, notify)
}

type detachSignalKey struct{}

func WithDetachSignal(ctx context.Context, signal <-chan struct{}) context.Context {
	return context.WithValue(ctx, detachSignalKey{}, signal)
}
