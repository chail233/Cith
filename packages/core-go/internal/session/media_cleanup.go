package session

import (
	"maps"
	"slices"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/media"
)

// MediaReferences 只扫描路径所在的文本，不序列化媒体数据。磁盘清理不持有会话锁。
func (m *Manager) MediaReferences() map[string]struct{} {
	m.mu.Lock()
	sessions := slices.Collect(maps.Values(m.sessions))
	m.mu.Unlock()

	refs := make(map[string]struct{})
	collect := func(text string) {
		for _, ref := range media.References(text) {
			refs[ref] = struct{}{}
		}
	}
	for _, s := range sessions {
		state := s.snapshot()
		collect(state.Summary)
		for _, msg := range state.Messages {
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
