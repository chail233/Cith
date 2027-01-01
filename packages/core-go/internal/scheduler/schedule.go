package scheduler

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

type ScheduleKind string

const (
	Once  ScheduleKind = "once"
	Every ScheduleKind = "every"
	Daily ScheduleKind = "daily"
	Cron  ScheduleKind = "cron"
)

type Schedule struct {
	Kind         ScheduleKind `json:"kind"`
	At           time.Time    `json:"at,omitzero"`
	EveryMinutes int          `json:"everyMinutes,omitempty"`
	Times        []string     `json:"times,omitempty"`
	Expr         string       `json:"expr,omitempty"`
}

func (s Schedule) equal(other Schedule) bool {
	return s.Kind == other.Kind && s.At.Equal(other.At) && s.EveryMinutes == other.EveryMinutes &&
		slices.Equal(s.Times, other.Times) && s.Expr == other.Expr
}

// Next 返回严格晚于 from 的下一次触发时间。每日和 Cron 规则使用 from 的时区。
func (s Schedule) Next(from time.Time) (time.Time, error) {
	switch s.Kind {
	case Once:
		if s.At.IsZero() || !s.At.After(from) {
			return time.Time{}, errors.New("一次性任务的时间必须晚于当前时间")
		}
		return s.At, nil
	case Every:
		if s.EveryMinutes < 1 || int64(s.EveryMinutes) > math.MaxInt64/int64(time.Minute) {
			return time.Time{}, errors.New("无效的周期分钟数")
		}
		return from.Add(time.Duration(s.EveryMinutes) * time.Minute), nil
	case Daily:
		if len(s.Times) == 0 {
			return time.Time{}, errors.New("每日任务至少需要一个时间点")
		}
		var next time.Time
		for _, value := range s.Times {
			clock, err := time.Parse("15:04", value)
			if err != nil {
				return time.Time{}, fmt.Errorf("无效的每日时间 %q，应为 HH:MM", value)
			}
			at := time.Date(from.Year(), from.Month(), from.Day(), clock.Hour(), clock.Minute(), 0, 0, from.Location())
			if !at.After(from) {
				at = at.AddDate(0, 0, 1)
			}
			if next.IsZero() || at.Before(next) {
				next = at
			}
		}
		return next, nil
	case Cron:
		if len(strings.Fields(s.Expr)) != 5 || strings.ContainsAny(s.Expr, "=@") {
			return time.Time{}, errors.New("需要五段 Cron 表达式")
		}
		rule, err := cron.ParseStandard(s.Expr)
		if err != nil {
			return time.Time{}, fmt.Errorf("解析 Cron 表达式失败: %w", err)
		}
		next := rule.Next(from)
		if next.IsZero() {
			return time.Time{}, errors.New("Cron 表达式没有可用的触发时间")
		}
		return next, nil
	default:
		return time.Time{}, fmt.Errorf("未知的定时规则 %q", s.Kind)
	}
}
