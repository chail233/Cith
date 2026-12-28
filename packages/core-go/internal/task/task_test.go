package task

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestStartOnceAndWait(t *testing.T) {
	var calls, starts atomic.Int32
	release := make(chan struct{})
	job := New(func(context.Context) (int, error) {
		calls.Add(1)
		<-release
		return 42, nil
	})
	if job.Status() != Pending || job.ID == "" || job.CreatedAt.IsZero() {
		t.Fatal("新任务应处于待启动状态并带有标识和创建时间")
	}

	var starters, waiters sync.WaitGroup
	for range 16 {
		waiters.Go(func() {
			if result, err := job.Wait(); result != 42 || err != nil {
				t.Errorf("等待结果为 %d, %v", result, err)
			}
		})
		starters.Go(func() {
			if job.Start(t.Context()) == nil {
				starts.Add(1)
			}
		})
	}
	starters.Wait()
	if starts.Load() != 1 || job.Status() != Running {
		t.Error("并发启动只应成功一次")
	}
	close(release)
	waiters.Wait()
	job.Cancel()
	if calls.Load() != 1 || job.Status() != Completed || job.Start(t.Context()) == nil {
		t.Fatal("完成的任务不能被取消或重新执行")
	}
}

func TestCancelBeforeStart(t *testing.T) {
	job := New(func(context.Context) (string, error) {
		t.Error("已取消的任务不应执行")
		return "", nil
	})
	job.Cancel()
	job.Cancel()
	if _, err := job.Wait(); !errors.Is(err, context.Canceled) || job.Status() != Cancelled {
		t.Fatalf("取消后等待应返回取消错误，实际为 %v", err)
	}
	if job.Start(t.Context()) == nil {
		t.Fatal("已取消的任务不能再启动")
	}
}

func TestCancelWaitsForExit(t *testing.T) {
	started, cleanup := make(chan struct{}), make(chan struct{})
	job := New(func(ctx context.Context) (int, error) {
		close(started)
		<-ctx.Done()
		<-cleanup
		return 0, nil
	})
	if err := job.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	<-started
	job.Cancel()
	select {
	case <-job.Done():
		t.Error("执行函数退出前不应通知完成")
	default:
	}
	close(cleanup)
	if _, err := job.Wait(); !errors.Is(err, context.Canceled) || job.Status() != Cancelled {
		t.Fatalf("运行中取消失败，错误为 %v", err)
	}
}

func TestParentDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		job := New(func(ctx context.Context) (int, error) {
			<-ctx.Done()
			return 0, ctx.Err()
		})
		if err := job.Start(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := job.Wait(); !errors.Is(err, context.DeadlineExceeded) || job.Status() != Cancelled {
			t.Fatalf("应保留父上下文的超时错误，实际为 %v", err)
		}
		expired := New(func(context.Context) (int, error) {
			t.Error("启动时父上下文已超时，不应执行")
			return 0, nil
		})
		if err := expired.Start(ctx); !errors.Is(err, context.DeadlineExceeded) || expired.Status() != Cancelled {
			t.Fatalf("应拒绝使用已超时的上下文启动，实际为 %v", err)
		}
	})
}

func TestFailure(t *testing.T) {
	want := errors.New("执行失败")
	job := New(func(context.Context) (int, error) { return 1, want })
	if err := job.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if result, err := job.Wait(); result != 1 || !errors.Is(err, want) || job.Status() != Failed {
		t.Fatalf("应保留部分结果和原始错误，实际为 %d, %v", result, err)
	}
}

func TestPanicFailsTask(t *testing.T) {
	job := New(func(context.Context) (int, error) { panic("异常退出") })
	if err := job.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := job.Wait(); err == nil || job.Status() != Failed {
		t.Fatal("执行函数 panic 后应通知等待方任务失败")
	}
}
