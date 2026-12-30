package session

import (
	"strings"
	"unicode/utf8"

	"charm.land/fantasy"
)

// 各提供商按分辨率或分块计费，这里为上下文里的每张图片预留估算额度。
const imageTokens = 1600

func estimateTokens(messages []fantasy.Message) int {
	total := 4 * len(messages)
	for _, msg := range messages {
		for _, part := range msg.Content {
			total += partTokens(part)
		}
	}
	return total
}

func textTokens(text string) int {
	units := 0
	for _, r := range text {
		if r < utf8.RuneSelf {
			units++
		} else {
			units += 4
		}
	}
	return (units + 3) / 4
}

func partTokens(part fantasy.MessagePart) int {
	if p, ok := fantasy.AsMessagePart[fantasy.TextPart](part); ok {
		return textTokens(p.Text)
	}
	if p, ok := fantasy.AsMessagePart[fantasy.ReasoningPart](part); ok {
		return textTokens(p.Text)
	}
	if p, ok := fantasy.AsMessagePart[fantasy.ToolCallPart](part); ok {
		return textTokens(p.ToolCallID) + textTokens(p.ToolName) + textTokens(p.Input)
	}
	if p, ok := fantasy.AsMessagePart[fantasy.ToolResultPart](part); ok {
		n := textTokens(p.ToolCallID)
		if out, ok := fantasy.AsToolResultOutputType[fantasy.ToolResultOutputContentText](p.Output); ok {
			return n + textTokens(out.Text)
		}
		if out, ok := fantasy.AsToolResultOutputType[fantasy.ToolResultOutputContentError](p.Output); ok && out.Error != nil {
			return n + textTokens(out.Error.Error())
		}
		if out, ok := fantasy.AsToolResultOutputType[fantasy.ToolResultOutputContentMedia](p.Output); ok {
			if strings.HasPrefix(out.MediaType, "image/") {
				return n + textTokens(out.Text) + imageTokens
			}
			return n + textTokens(out.Text) + (len(out.Data)+3)/4
		}
		return n
	}
	if p, ok := fantasy.AsMessagePart[fantasy.FilePart](part); ok {
		if strings.HasPrefix(p.MediaType, "image/") {
			return textTokens(p.Filename) + imageTokens
		}
		return textTokens(p.Filename) + (len(p.Data)+2)/3
	}
	return 0
}
