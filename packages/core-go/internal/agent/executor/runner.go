package executor

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/config"
	"github.com/chail233/Cith/packages/core-go/internal/event"
	"github.com/chail233/Cith/packages/core-go/internal/task"
)

const (
	autoWait      = 5 * time.Second
	taskRetention = 5 * time.Minute
)

func (m *ToolTaskManager) execute(t *ToolTask, mode ExecutionMode) (fantasy.ToolResponse, error) {
	if t.approval.Status != ApprovalNone {
		return fantasy.ToolResponse{}, errors.New("当前仅支持直接放行的工具任务")
	}
	if t.notify == nil {
		return fantasy.ToolResponse{}, errors.New("后台工具缺少完成回调")
	}
	if err := m.register(t); err != nil {
		return fantasy.ToolResponse{}, err
	}

	ctx, cancel := taskContext()
	if err := t.task.Start(ctx); err != nil {
		cancel()
		m.remove(t.task.ID)
		return fantasy.ToolResponse{}, err
	}

	if mode == ModeAuto {
		select {
		case <-t.task.Done():
			cancel()
			m.remove(t.task.ID)
			return t.task.Wait()
		case <-time.After(autoWait):
		case <-t.detach:
		}
	}

	go m.notifyWhenDone(t, cancel)
	data, _ := json.Marshal(map[string]string{
		"taskId":  t.task.ID,
		"status":  string(task.Running),
		"message": "任务已转入后台，完成后会自动通知。",
	})
	return fantasy.NewTextResponse(string(data)), nil
}

func taskContext() (context.Context, context.CancelFunc) {
	if cfg := config.Get(); cfg != nil && cfg.ToolTimeout > 0 {
		return context.WithTimeout(context.Background(), time.Duration(cfg.ToolTimeout)*time.Millisecond)
	}
	return context.Background(), func() {}
}

func (m *ToolTaskManager) remove(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.tasks, id)
}

func (m *ToolTaskManager) notifyWhenDone(t *ToolTask, cancel context.CancelFunc) {
	result, err := t.task.Wait()
	if cancel != nil {
		cancel()
	}
	id := t.task.ID
	time.AfterFunc(taskRetention, func() { m.remove(id) })
	notify := t.notify
	t.notify = nil
	if notify == nil {
		return
	}
	defer func() {
		if v := recover(); v != nil {
			slog.Error("后台工具完成回调异常", "任务", id, "错误", v)
		}
	}()
	notify(t.resultEvent(result, err))
}

func (t *ToolTask) resultEvent(result fantasy.ToolResponse, err error) event.Event {
	kind := event.ToolCompleted
	payload := map[string]string{
		"taskId":     t.task.ID,
		"toolCallId": t.call.ID,
		"tool":       t.call.Name,
		"status":     string(t.status()),
	}
	var files []fantasy.FilePart
	switch {
	case t.approval.Status == ApprovalRejected || t.approval.Status == ApprovalExpired || t.approval.Status == ApprovalCancelled:
		kind = event.ToolRejected
		payload["status"] = string(t.approval.Status)
		payload["reason"] = t.approval.Reason
	case err != nil:
		payload["error"] = err.Error()
	case result.IsError:
		payload["error"] = result.Content
	default:
		payload["result"] = result.Content
		if len(result.Data) > 0 {
			files = append(files, fantasy.FilePart{Data: result.Data, MediaType: result.MediaType})
		}
	}
	payload["type"] = string(kind)
	data, _ := json.Marshal(payload)
	return event.Event{
		Type:    kind,
		Message: fantasy.NewUserMessage(string(data), files...),
		Wake:    true,
	}
}
