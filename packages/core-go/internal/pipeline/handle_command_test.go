package pipeline

import (
	"slices"
	"testing"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/config"
)

func TestParseCommand(t *testing.T) {
	for _, tc := range []struct {
		text   string
		name   string
		args   []string
		prefix bool
	}{
		{"", "", nil, false},
		{"请看 #help", "", nil, false},
		{" # ", "", nil, true},
		{"# help", "", nil, true},
		{"  #help  ", "help", nil, true},
		{"#test  第一项\t二\n3 ", "test", []string{"第一项", "二", "3"}, true},
	} {
		name, args, prefix := parseCommand(tc.text)
		if name != tc.name || !slices.Equal(args, tc.args) || prefix != tc.prefix {
			t.Errorf("解析 %q 得到 %q %v %v", tc.text, name, args, prefix)
		}
	}
}

func TestCommandFallthrough(t *testing.T) {
	for _, message := range [][]adapter.MessageSegment{
		{{Type: "text", Data: map[string]any{"text": "普通消息"}}},
		{{Type: "text", Data: map[string]any{"text": "#unknown"}}},
		{{Type: "voice", Data: map[string]any{"text": "#help"}}},
		{{Type: "text", Data: map[string]any{"text": 42}}},
	} {
		ctx := Context{NormalEvent: adapter.NormalEvent{Message: message}}
		handleCommand(&ctx, &config.Config{})
		if ctx.Handled {
			t.Errorf("消息应继续分发: %v", message)
		}
	}
}
