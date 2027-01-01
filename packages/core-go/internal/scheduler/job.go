package scheduler

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
)

const (
	onceGrace      = 30 * time.Minute
	recurringGrace = 5 * time.Minute
)

type Job struct {
	ID        string        `json:"id"`
	Title     string        `json:"title"`
	Prompt    string        `json:"prompt"`
	Space     adapter.Space `json:"space"`
	CreatorID string        `json:"creatorId"`
	Schedule  Schedule      `json:"schedule"`
	Enabled   bool          `json:"enabled"`
	CreatedAt time.Time     `json:"createdAt"`
	LastRun   time.Time     `json:"lastRun,omitzero"`
	NextRun   time.Time     `json:"nextRun,omitzero"`
}

func (j Job) clone() Job {
	j.Schedule.Times = slices.Clone(j.Schedule.Times)
	return j
}

func (j Job) validate() error {
	if j.Space.Channel == "" || j.Space.From == "" || j.Space.ID == "" || j.CreatorID == "" {
		return errors.New("定时任务缺少目标会话或创建者")
	}
	if strings.TrimSpace(j.Prompt) == "" && strings.TrimSpace(j.Title) == "" {
		return errors.New("定时任务的标题和提示词不能同时为空")
	}
	return nil
}

// advance 合并错过的周期，每次最多补发一次。LastRun 记录投递时间，不代表执行完成。
func (j *Job) advance(now time.Time) (bool, error) {
	late := now.Sub(j.NextRun)
	fire := late <= recurringGrace
	switch j.Schedule.Kind {
	case Once:
		fire = late <= onceGrace
		j.Enabled = false
		j.NextRun = time.Time{}
	case Every:
		// 沿用原来的时间基准，避免迟到或重启导致周期漂移。
		period := time.Duration(j.Schedule.EveryMinutes) * time.Minute
		j.NextRun = now.Add(period - late%period)
	default:
		next, err := j.Schedule.Next(now)
		if err != nil {
			return false, err
		}
		j.NextRun = next
	}
	if fire {
		j.LastRun = now
	}
	return fire, nil
}
