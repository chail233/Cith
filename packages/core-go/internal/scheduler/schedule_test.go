package scheduler

import (
	"testing"
	"time"
)

func TestScheduleNext(t *testing.T) {
	loc := time.FixedZone("UTC+8", 8*60*60)
	from := time.Date(2026, 1, 2, 9, 0, 0, 0, loc) // 周五
	for _, tc := range []struct {
		rule Schedule
		want time.Time
	}{
		{Schedule{Kind: Once, At: from.Add(time.Second)}, from.Add(time.Second)},
		{Schedule{Kind: Every, EveryMinutes: 7}, from.Add(7 * time.Minute)},
		{Schedule{Kind: Daily, Times: []string{"22:00", "09:00", "09:15"}}, from.Add(15 * time.Minute)},
		{Schedule{Kind: Daily, Times: []string{"08:30"}}, from.Add(23*time.Hour + 30*time.Minute)},
		{Schedule{Kind: Cron, Expr: "0 9 * * 1-5"}, from.AddDate(0, 0, 3)},
	} {
		got, err := tc.rule.Next(from)
		if err != nil || !got.Equal(tc.want) {
			t.Errorf("%+v 下次触发应为 %v，得到 %v, %v", tc.rule, tc.want, got, err)
		}
	}
	for _, rule := range []Schedule{
		{}, {Kind: Once}, {Kind: Once, At: from}, {Kind: Every}, {Kind: Every, EveryMinutes: 500000000},
		{Kind: Daily}, {Kind: Daily, Times: []string{"08:00", "25:00"}},
		{Kind: Cron, Expr: "0 9 * *"}, {Kind: Cron, Expr: "0 0 31 2 *"},
		{Kind: Cron, Expr: "*/0 * * * *"}, {Kind: Cron, Expr: "@daily"},
	} {
		if _, err := rule.Next(from); err == nil {
			t.Errorf("应拒绝无效规则 %+v", rule)
		}
	}
}
