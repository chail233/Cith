package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/agent"
	"github.com/chail233/Cith/packages/core-go/internal/config"
	"github.com/chail233/Cith/packages/core-go/internal/event"
	"github.com/chail233/Cith/packages/core-go/internal/scheduler"
	"github.com/chail233/Cith/packages/core-go/internal/session"
)

func onFire(ctx context.Context, job scheduler.Job) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	cfg := config.Get()
	if cfg == nil || !cfg.IsTarget(job.Space.From, job.Space.ID) {
		return fmt.Errorf("定时任务 %s 的目标会话不在白名单内", job.ID)
	}
	a, ok := adapter.Get(job.Space.Channel)
	if !ok {
		return fmt.Errorf("定时任务找不到适配器 %q", job.Space.Channel)
	}
	// 重启补执行可能早于反向连接。只限制等待连接的时间，不限制 Agent 运行时间。
	if waiter, ok := a.(interface{ WaitConnected(context.Context) error }); ok {
		waitCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		err := waiter.WaitConnected(waitCtx)
		cancel()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			slog.Warn("通道尚未连接，定时唤醒将继续执行", "任务", job.ID, "错误", err)
		}
	}
	name := adapter.ResolveName(job.CreatorID, cfg.Members, job.CreatorID)
	data, err := json.Marshal(map[string]string{
		"type":        string(event.Scheduled),
		"taskId":      job.ID,
		"title":       job.Title,
		"prompt":      job.Prompt,
		"creatorId":   job.CreatorID,
		"creatorName": name,
		"scheduledAt": job.NextRun.Local().Format(time.DateTime),
		"time":        time.Now().Format(time.DateTime),
	})
	if err != nil {
		return err
	}

	s := session.GlobalSessionManager.GetSession(job.Space, a)
	_, err = agent.Dispatch(ctx, s, event.Event{
		Type:       event.Scheduled,
		Message:    fantasy.NewUserMessage(string(data)),
		Wake:       true,
		NeedReply:  false,
		UserID:     job.CreatorID,
		SenderName: name,
		IsAdmin:    slices.Contains(cfg.Owner, job.CreatorID),
	})
	return err
}
