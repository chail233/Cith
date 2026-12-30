package session

import (
	"maps"
	"regexp"
	"slices"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/config"
)

var imageReference = regexp.MustCompile(regexp.QuoteMeta(config.ImagesDir) + `/[0-9a-f]{64}/[0-9a-f]{64}\.(png|jpeg|gif|webp)`)

// ImageReferences 只扫描路径所在的文本，不序列化图片数据。磁盘清理不持有会话锁。
func (m *Manager) ImageReferences() map[string]struct{} {
	m.mu.Lock()
	sessions := slices.Collect(maps.Values(m.sessions))
	m.mu.Unlock()

	refs := make(map[string]struct{})
	collect := func(text string) {
		for _, ref := range imageReference.FindAllString(text, -1) {
			refs[ref] = struct{}{}
		}
	}
	for _, s := range sessions {
		s.msgLock.Lock()
		messages := slices.Clone(s.messages)
		for _, e := range s.pendingEvents {
			messages = append(messages, e.Message)
		}
		summary := s.Summary
		s.msgLock.Unlock()

		collect(summary)
		for _, msg := range messages {
			for _, part := range msg.Content {
				if p, ok := fantasy.AsMessagePart[fantasy.TextPart](part); ok {
					collect(p.Text)
				} else if p, ok := fantasy.AsMessagePart[fantasy.ReasoningPart](part); ok {
					collect(p.Text)
				} else if p, ok := fantasy.AsMessagePart[fantasy.ToolCallPart](part); ok {
					collect(p.Input)
				} else if p, ok := fantasy.AsMessagePart[fantasy.FilePart](part); ok {
					collect(p.Filename)
				} else if p, ok := fantasy.AsMessagePart[fantasy.ToolResultPart](part); ok {
					if out, ok := fantasy.AsToolResultOutputType[fantasy.ToolResultOutputContentText](p.Output); ok {
						collect(out.Text)
					} else if out, ok := fantasy.AsToolResultOutputType[fantasy.ToolResultOutputContentMedia](p.Output); ok {
						collect(out.Text)
					} else if out, ok := fantasy.AsToolResultOutputType[fantasy.ToolResultOutputContentError](p.Output); ok && out.Error != nil {
						collect(out.Error.Error())
					}
				}
			}
		}
	}
	return refs
}
