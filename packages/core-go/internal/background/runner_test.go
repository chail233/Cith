package background

import (
	"context"
	"errors"
	"testing"
)

func TestRunnerShutdown(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r := New(ctx, 1)
	started := make(chan struct{})
	release := make(chan struct{})
	if err := r.Go(func(ctx context.Context) {
		close(started)
		<-ctx.Done()
		<-release
	}); err != nil {
		t.Fatal(err)
	}
	<-started
	result := make(chan error, 1)
	if err := r.Go(func(ctx context.Context) { result <- ctx.Err() }); err != nil {
		t.Fatal(err)
	}
	cancel()
	if err := r.Go(func(context.Context) { t.Error("退出后不应接收任务") }); err == nil {
		t.Fatal("退出后应拒绝提交")
	}
	close(release)
	r.StopAndWait()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("排队任务应看到取消信号，实际为 %v", err)
		}
	default:
		t.Fatal("退出前应等待队列中的清理逻辑执行完毕")
	}
}
