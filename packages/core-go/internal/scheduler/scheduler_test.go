package scheduler

import (
	"context"
	"os"
	"testing"
	"testing/synctest"
	"time"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
)

var space = adapter.Space{Channel: "onebot", From: "group", ID: "123"}

func createJob(t *testing.T, s *Scheduler, rule Schedule) Job {
	t.Helper()
	job, err := s.Create(Job{Space: space, CreatorID: "42", Prompt: "检查消息", Schedule: rule})
	if err != nil {
		t.Fatal(err)
	}
	return job
}

func TestSameDeadlineAndReschedule(t *testing.T) {
	t.Chdir(t.TempDir())
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		s := NewScheduler()
		fired := make(chan string, 5)
		release := make(chan struct{})
		defer close(release)
		if err := s.Start(ctx, func(ctx context.Context, j Job) error {
			// 回调能读到已提交的状态，慢回调不阻塞其余任务。
			if current, ok := s.Get(j.ID); !ok || current.Enabled || current.LastRun.IsZero() {
				t.Error("回调前应已更新一次性任务状态")
			}
			fired <- j.ID
			<-release
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		late := createJob(t, s, Schedule{Kind: Once, At: start.Add(time.Hour)})
		synctest.Wait()
		rule := Schedule{Kind: Once, At: start.Add(time.Minute)}
		a, b := createJob(t, s, rule), createJob(t, s, rule)
		removed := createJob(t, s, rule)
		if err := s.Delete(removed.ID); err != nil {
			t.Fatal(err)
		}
		late.Schedule.At = start.Add(time.Minute + time.Second)
		if err := s.Update(late); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if len(fired) != 2 {
			t.Fatalf("同一时刻应触发两个任务，实际 %d", len(fired))
		}
		seen := map[string]bool{<-fired: true, <-fired: true}
		if !seen[a.ID] || !seen[b.ID] {
			t.Fatal("到期任务漏发或重复")
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if len(fired) != 1 || <-fired != late.ID {
			t.Fatal("修改后的触发时间未生效")
		}
	})
}

func TestRestartCatchUp(t *testing.T) {
	t.Chdir(t.TempDir())
	synctest.Test(t, func(t *testing.T) {
		s := NewScheduler()
		fired := make(chan Job, 8)
		callback := func(_ context.Context, j Job) error { fired <- j; return nil }
		ctx, stop := context.WithCancel(t.Context())
		if err := s.Start(ctx, callback); err != nil {
			t.Fatal(err)
		}
		if err := s.Start(ctx, callback); err == nil {
			t.Fatal("不应重复启动")
		}
		start := time.Now()
		once := createJob(t, s, Schedule{Kind: Once, At: start.Add(5 * time.Minute)})
		expired := createJob(t, s, Schedule{Kind: Once, At: start.Add(time.Minute)})
		repeat := createJob(t, s, Schedule{Kind: Every, EveryMinutes: 30})
		skipped := createJob(t, s, Schedule{Kind: Every, EveryMinutes: 10})
		stop()
		time.Sleep(33 * time.Minute)
		if len(fired) != 0 {
			t.Fatal("取消后仍在调度")
		}
		ctx, stop = context.WithCancel(t.Context())
		defer stop()
		s = NewScheduler()
		if err := s.Start(ctx, callback); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if len(fired) != 2 {
			t.Fatalf("应补执行两个任务，实际 %d", len(fired))
		}
		seen := map[string]bool{(<-fired).ID: true, (<-fired).ID: true}
		if !seen[once.ID] || !seen[repeat.ID] {
			t.Fatal("补执行对象有误")
		}
		if j, ok := s.Get(expired.ID); !ok || j.Enabled || !j.LastRun.IsZero() {
			t.Fatal("已过期任务不应标记为已触发")
		}
		if j, _ := s.Get(repeat.ID); !j.NextRun.Equal(start.Add(time.Hour)) {
			t.Fatal("补执行后周期发生漂移")
		}
		time.Sleep(7 * time.Minute)
		synctest.Wait()
		if len(fired) != 1 || (<-fired).ID != skipped.ID {
			t.Fatal("跳过的周期任务未按原时间表继续执行")
		}
	})
}

func TestPauseAndResume(t *testing.T) {
	t.Chdir(t.TempDir())
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		s := NewScheduler()
		fired := make(chan Job, 2)
		if err := s.Start(ctx, func(_ context.Context, j Job) error { fired <- j; return nil }); err != nil {
			t.Fatal(err)
		}
		j := createJob(t, s, Schedule{Kind: Every, EveryMinutes: 2})
		j.Enabled = false
		if err := s.Update(j); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Minute)
		synctest.Wait()
		if len(fired) != 0 {
			t.Fatal("暂停后仍有任务触发")
		}
		j.Enabled = true
		if err := s.Update(j); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Minute)
		j.Prompt = "新的提示"
		if err := s.Update(j); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if len(fired) != 1 || (<-fired).Prompt != j.Prompt {
			t.Fatal("只修改提示词不应重置周期")
		}
	})
}

func TestRetryAfterSaveFailure(t *testing.T) {
	t.Chdir(t.TempDir())
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		s := NewScheduler()
		fired := make(chan Job, 2)
		if err := s.Start(ctx, func(_ context.Context, j Job) error { fired <- j; return nil }); err != nil {
			t.Fatal(err)
		}
		j := createJob(t, s, Schedule{Kind: Once, At: time.Now().Add(time.Minute)})
		synctest.Wait()
		// 临时让目标路径不能被重命名覆盖。
		if err := os.Remove(storePath); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(storePath, 0700); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if got, _ := s.Get(j.ID); !got.Enabled || len(fired) != 0 {
			t.Fatal("写入失败时不应提前触发或禁用任务")
		}
		if err := os.Remove(storePath); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if len(fired) != 1 || !(<-fired).NextRun.Equal(j.NextRun) {
			t.Fatal("重试时应保留原定时间并且仅投递一次")
		}
	})
}

func TestStoreErrors(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.MkdirAll(".cith", 0700); err != nil {
		t.Fatal(err)
	}
	const file = ".cith/schedule.json"
	if err := os.WriteFile(file, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	s := NewScheduler()
	callback := func(context.Context, Job) error { return nil }
	if err := s.Start(t.Context(), callback); err == nil {
		t.Fatal("应报告损坏的任务文件")
	}
	if data, _ := os.ReadFile(file); string(data) != "{" {
		t.Fatal("损坏文件被覆盖")
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := s.Start(t.Context(), callback); err != nil {
		t.Fatal(err)
	}
	j := createJob(t, s, Schedule{Kind: Daily, Times: []string{"09:00"}})
	j.Schedule.Times[0] = "10:00"
	other := space
	other.ConversationID = "other"
	if got := s.List(space); len(got) != 1 || got[0].Schedule.Times[0] != "09:00" || len(s.List(other)) != 0 {
		t.Fatal("任务副本或会话隔离失效")
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(file, 0700); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(j.ID); err == nil {
		t.Fatal("写入失败时应返回错误")
	}
	if _, ok := s.Get(j.ID); !ok {
		t.Fatal("写入失败后内存中的任务丢失")
	}
}
