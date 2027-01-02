package background

import (
	"context"

	"github.com/alitto/pond/v2"
)

type Runner struct {
	pool pond.Pool
}

func New(ctx context.Context, concurrency int) *Runner {
	return &Runner{pool: pond.NewPool(concurrency, pond.WithContext(ctx))}
}

// Context 用于派生工具超时和投递完成回执，生命周期与任务池一致。
func (r *Runner) Context() context.Context {
	return r.pool.Context()
}

// Go 提交任务后立即返回。已入队的任务可能在服务取消后才获得执行位置，
// 此时仍需运行清理逻辑，业务操作开始前应检查 ctx。
func (r *Runner) Go(fn func(context.Context)) error {
	return r.pool.Go(func() { fn(r.Context()) })
}

func (r *Runner) StopAndWait() {
	r.pool.StopAndWait()
}
