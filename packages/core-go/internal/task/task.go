package task

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"sync"
	"time"
)

type Status string

const (
	Pending   Status = "pending"
	Running   Status = "running"
	Completed Status = "completed"
	Failed    Status = "failed"
	Cancelled Status = "cancelled"
)

type Task[T any] struct {
	ID        string
	CreatedAt time.Time

	mu        sync.Mutex
	status    Status
	startedAt time.Time
	endedAt   time.Time
	execute   func(context.Context) (T, error)
	cancel    context.CancelFunc
	done      chan struct{}
	result    T
	err       error
}

func New[T any](fn func(context.Context) (T, error)) *Task[T] {
	return &Task[T]{
		ID:        rand.Text(),
		CreatedAt: time.Now(),
		status:    Pending,
		execute:   fn,
		done:      make(chan struct{}),
	}
}

// Start 异步执行任务，只有第一次从 Pending 启动时才会执行。
func (t *Task[T]) Start(ctx context.Context) error {
	ctx, err := t.begin(ctx)
	if err != nil {
		return err
	}
	go t.run(ctx)
	return nil
}

// Run 在当前 goroutine 内执行，供任务池控制实际并发。排队期间已取消的任务不会再执行。
func (t *Task[T]) Run(ctx context.Context) {
	ctx, err := t.begin(ctx)
	if err == nil {
		t.run(ctx)
	}
}

func (t *Task[T]) begin(ctx context.Context) (context.Context, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.status != Pending {
		return nil, errors.New("任务已启动或已取消")
	}
	if err := ctx.Err(); err != nil {
		t.finish(Cancelled, err)
		return nil, err
	}
	ctx, t.cancel = context.WithCancel(ctx)
	t.status = Running
	t.startedAt = time.Now()
	return ctx, nil
}

func (t *Task[T]) run(ctx context.Context) {
	var err error
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("任务执行发生 panic: %v", v)
		}
		t.mu.Lock()
		defer t.mu.Unlock()
		ctxErr := ctx.Err()
		t.cancel()
		switch {
		case ctxErr != nil:
			t.finish(Cancelled, ctxErr)
		case err != nil:
			t.finish(Failed, err)
		default:
			t.finish(Completed, nil)
		}
	}()
	t.result, err = t.execute(ctx)
}

// CancelPending 在排队超时或服务退出时立即唤醒等待者。执行中的任务由其上下文取消。
func (t *Task[T]) CancelPending(err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.status == Pending && err != nil {
		t.finish(Cancelled, err)
	}
}

// Cancel 立即取消待启动的任务。运行中的任务需响应上下文取消信号并自行退出。
func (t *Task[T]) Cancel() {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch t.status {
	case Pending:
		t.finish(Cancelled, context.Canceled)
	case Running:
		t.cancel()
	}
}

// 调用方须持有 mu。关闭 done 后，所有等待方都能读取最终结果。
func (t *Task[T]) finish(status Status, err error) {
	t.status = status
	t.endedAt = time.Now()
	t.err = err
	t.execute = nil
	t.cancel = nil
	close(t.done)
}

func (t *Task[T]) Status() Status {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.status
}

func (t *Task[T]) Done() <-chan struct{} {
	return t.done
}

// Wait 可在启动前调用，多个等待方共享同一份结果。
func (t *Task[T]) Wait() (T, error) {
	<-t.done
	return t.result, t.err
}
