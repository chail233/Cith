package scheduler

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/chail233/Cith/packages/core-go/internal/config"
)

const storePath = config.RootDir + "/schedule.json"

func loadJobs() (map[string]Job, error) {
	data, err := os.ReadFile(storePath)
	if errors.Is(err, os.ErrNotExist) {
		return make(map[string]Job), nil
	}
	if err != nil {
		return nil, err
	}
	var jobs map[string]Job
	if err := json.Unmarshal(data, &jobs); err != nil {
		return nil, fmt.Errorf("解析定时任务失败: %w", err)
	}
	if jobs == nil {
		return nil, errors.New("定时任务文件不能为空值")
	}
	now := time.Now()
	for id, j := range jobs {
		if id == "" || j.ID != id || j.Enabled == j.NextRun.IsZero() {
			return nil, fmt.Errorf("定时任务 %q 的 ID 或调度状态无效", id)
		}
		if err := j.validate(); err != nil {
			return nil, fmt.Errorf("定时任务 %q 无效: %w", id, err)
		}
		// 保留落盘的 NextRun，过期任务由调度循环统一判断是否补发。
		if j.Schedule.Kind == Once {
			if j.Schedule.At.IsZero() || (j.Enabled && !j.NextRun.Equal(j.Schedule.At)) {
				return nil, fmt.Errorf("一次性任务 %q 的时间无效", id)
			}
		} else if _, err := j.Schedule.Next(now); err != nil {
			return nil, fmt.Errorf("定时任务 %q 的规则无效: %w", id, err)
		}
	}
	return jobs, nil
}

// 调用方持锁，同目录临时文件写入成功后才替换旧文件。
func saveJobs(jobs map[string]Job) error {
	if err := os.MkdirAll(config.RootDir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(config.RootDir, ".schedule-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	err = enc.Encode(jobs)
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), storePath)
}
