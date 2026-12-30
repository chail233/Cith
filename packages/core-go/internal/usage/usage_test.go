package usage

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"charm.land/fantasy"
)

func TestNormalize(t *testing.T) {
	for _, tc := range []struct {
		provider           string
		input, read, write int64
	}{
		{"openai", 70, 30, 0},
		{"openai-compatible", 70, 30, 0},
		{"openrouter", 70, 30, 0},
		{"anthropic", 60, 30, 10},
		{"google", 100, 30, 0},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			got := normalize(tc.provider, fantasy.Usage{InputTokens: tc.input, CacheReadTokens: tc.read, CacheCreationTokens: tc.write, OutputTokens: 20, ReasoningTokens: 8})
			if got.InputTokens != 100 || got.OutputTokens != 20 || got.TotalTokens != 120 || got.ReasoningTokens != 8 || got.CacheReadTokens != 30 || got.CacheCreationTokens != tc.write || !got.Reported {
				t.Fatalf("用量重复或缺失：%+v", got)
			}
		})
	}
	if normalize("openai", fantasy.Usage{}).Reported {
		t.Fatal("没有返回用量时不应标记为已上报")
	}
	if got := normalize("google", fantasy.Usage{TotalTokens: 17}); got.TotalTokens != 17 || !got.Reported {
		t.Fatal("应保留仅返回的总量")
	}
}

func TestRecordUsage(t *testing.T) {
	t.Chdir(t.TempDir())
	start := time.Date(2026, 12, 31, 23, 59, 59, 0, time.Local)
	var wg sync.WaitGroup
	for i := range 24 {
		wg.Go(func() {
			r := Record{Time: start, SessionID: fmt.Sprint(i), Purpose: Chat}
			if err := RecordUsage(r); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if err := RecordUsage(Record{Time: start.Add(time.Second), Purpose: Summary}); err != nil {
		t.Fatal(err)
	}
	for day, n := range map[string]int{"2026-12-31": 24, "2027-01-01": 1} {
		path := filepath.Join(".cith", "usage", day+".json")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var records []Record
		if err := json.Unmarshal(data, &records); err != nil || len(records) != n {
			t.Fatalf("写入记录数 %d，期望 %d，错误 %v", len(records), n, err)
		}
		seen := map[string]bool{}
		for _, r := range records {
			if seen[r.SessionID] || r.Time.Format(time.DateOnly) != day {
				t.Fatal("记录重复或日期错误", r)
			}
			seen[r.SessionID] = true
		}
	}
}

func TestInvalidHistoryPreserved(t *testing.T) {
	t.Chdir(t.TempDir())
	now := time.Now()
	path := filepath.Join(".cith", "usage", now.Format(time.DateOnly)+".json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "[{", "{}"} {
		if err := os.WriteFile(path, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if err := RecordUsage(Record{Time: now}); err == nil {
			t.Fatal("未拒绝损坏的历史文件")
		}
		data, err := os.ReadFile(path)
		if err != nil || string(data) != bad {
			t.Fatal("原文件被覆盖", err)
		}
	}
}
