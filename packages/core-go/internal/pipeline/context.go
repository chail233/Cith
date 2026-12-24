package pipeline

import (
	"slices"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
)

type Context struct {
	adapter.NormalEvent
	SenderName string
	IsAdmin    bool
	IsTarget   bool
	Handled    bool
}

func (p Pipeline) buildContext(event adapter.NormalEvent) Context {
	for i := range event.Message {
		seg := &event.Message[i]
		if seg.Type != "mention" {
			continue
		}
		if name, _ := seg.Data["name"].(string); name != "" {
			continue
		}
		if seg.Data == nil {
			seg.Data = make(map[string]any)
		}
		id, _ := seg.Data["id"].(string)
		seg.Data["name"] = resolveName(id, p.cfg.Members, "")
	}

	ctx := Context{
		NormalEvent: event,
		SenderName:  resolveName(event.UserID, p.cfg.Members, event.NickName),
		IsAdmin:     slices.Contains(p.cfg.Owner, event.UserID),
	}

	switch event.Space.From {
	case "user":
		ctx.IsTarget = len(p.cfg.TargetUserID) == 0 || slices.Contains(p.cfg.TargetUserID, event.Space.ID)
	case "group":
		ctx.IsTarget = len(p.cfg.TargetGroupID) == 0 || slices.Contains(p.cfg.TargetGroupID, event.Space.ID)
	}
	return ctx
}

func resolveName(id string, members map[string]string, fallbackName string) string {
	if name := members[id]; id != "" && name != "" {
		return name
	}
	if fallbackName != "" {
		return fallbackName
	}
	return "未知"
}
