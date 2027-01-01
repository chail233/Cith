package scheduler

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
)

var GlobalScheduler = NewScheduler()

type Scheduler struct {
	mu      sync.Mutex
	jobs    map[string]Job
	changed chan struct{}
	done    <-chan struct{}
	workers sync.WaitGroup
}

func NewScheduler() *Scheduler { return &Scheduler{} }

// Start 恢复任务并启动单个定时器。取消 ctx 后停止调度，回调也会收到取消信号。
// onFire 收到的是触发前的任务快照，NextRun 是本次原定的触发时间。
func (s *Scheduler) Start(ctx context.Context, onFire func(context.Context, Job) error) error {
	if onFire == nil {
		return errors.New("缺少定时任务回调")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active() {
		return errors.New("调度器已启动")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	jobs, err := loadJobs()
	if err != nil {
		return err
	}
	s.jobs = jobs
	s.changed = make(chan struct{}, 1)
	s.done = ctx.Done()
	changed := s.changed
	s.workers.Go(func() { s.run(ctx, changed, onFire) })
	return nil
}

// Wait 在取消启动上下文后等待调度循环和已经触发的回调退出。
func (s *Scheduler) Wait() { s.workers.Wait() }

// 调用方持锁。
func (s *Scheduler) active() bool {
	select {
	case <-s.done:
		return false
	default:
		return s.changed != nil
	}
}

// Create 自动分配 ID 并启用任务，返回包含下次触发时间的副本。
func (s *Scheduler) Create(job Job) (Job, error) {
	if err := job.validate(); err != nil {
		return Job{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	next, err := job.Schedule.Next(now)
	if err != nil {
		return Job{}, err
	}
	job.ID = rand.Text()
	job.CreatedAt = now
	job.LastRun = time.Time{}
	job.NextRun = next
	job.Enabled = true
	if err := s.commit(job.ID, job.clone()); err != nil {
		return Job{}, err
	}
	return job, nil
}

// Update 仅修改标题、提示词、规则和启用状态，保留任务归属和已记录的投递时间。
func (s *Scheduler) Update(job Job) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.jobs[job.ID]
	if !ok {
		return errors.New("定时任务不存在")
	}
	old.Title, old.Prompt = job.Title, job.Prompt
	if err := old.validate(); err != nil {
		return err
	}
	if !old.Schedule.equal(job.Schedule) || (!old.Enabled && job.Enabled) {
		next, err := job.Schedule.Next(time.Now())
		if err != nil {
			return err
		}
		old.Schedule = job.Schedule
		old.NextRun = next
	}
	old.Enabled = job.Enabled
	if !old.Enabled {
		old.NextRun = time.Time{}
	}
	return s.commit(old.ID, old.clone())
}

func (s *Scheduler) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.jobs[id]; !ok {
		return errors.New("定时任务不存在")
	}
	return s.commit(id, Job{})
}

// 新状态落盘成功后再替换内存快照，合并连续的重排通知。
func (s *Scheduler) commit(id string, job Job) error {
	if !s.active() {
		return errors.New("调度器未启动")
	}
	jobs := maps.Clone(s.jobs)
	if job.ID == "" {
		delete(jobs, id)
	} else {
		jobs[id] = job
	}
	if err := saveJobs(jobs); err != nil {
		return err
	}
	s.jobs = jobs
	select {
	case s.changed <- struct{}{}:
	default:
	}
	return nil
}

func (s *Scheduler) Get(id string) (Job, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	job, ok := s.jobs[id]
	return job.clone(), ok
}

func (s *Scheduler) List(space adapter.Space) []Job {
	s.mu.Lock()
	defer s.mu.Unlock()
	var list []Job
	for _, j := range s.jobs {
		if j.Space == space {
			list = append(list, j.clone())
		}
	}
	slices.SortFunc(list, func(a, b Job) int {
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return list
}

func (s *Scheduler) run(ctx context.Context, changed <-chan struct{}, onFire func(context.Context, Job) error) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-changed:
		case <-timer.C:
		}
		due, next, err := s.tick(ctx)
		if err != nil {
			slog.Error("更新定时任务失败，稍后重试", "错误", err)
			next = time.Now().Add(time.Second)
		}
		if next.IsZero() {
			timer.Stop()
		} else {
			timer.Reset(time.Until(next))
		}
		for _, job := range due {
			s.workers.Go(func() {
				if err := onFire(ctx, job); err != nil && ctx.Err() == nil {
					slog.Warn("投递定时任务失败", "任务", job.ID, "错误", err)
				}
			})
		}
	}
}

// 一次扫描取出全部到期任务并找到最近的下次触发时间，整批落盘后才允许投递。
func (s *Scheduler) tick(ctx context.Context) ([]Job, time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var next time.Time
	var due []Job
	var updated map[string]Job
	if ctx.Err() != nil {
		return nil, next, nil
	}
	now := time.Now()
	for id, j := range s.jobs {
		if !j.Enabled {
			continue
		}
		if !j.NextRun.After(now) {
			if updated == nil {
				updated = maps.Clone(s.jobs)
			}
			fire, err := j.advance(now)
			if err != nil {
				return nil, time.Time{}, err
			}
			if fire {
				due = append(due, s.jobs[id].clone())
			}
			updated[id] = j
		}
		if j.Enabled && (next.IsZero() || j.NextRun.Before(next)) {
			next = j.NextRun
		}
	}
	if updated != nil {
		if err := saveJobs(updated); err != nil {
			return nil, time.Time{}, err
		}
		s.jobs = updated
	}
	return due, next, nil
}
