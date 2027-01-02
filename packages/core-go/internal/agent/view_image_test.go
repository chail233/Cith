package agent

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"os"
	"slices"
	"testing"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/config"
	"github.com/chail233/Cith/packages/core-go/internal/session"
	"github.com/chail233/Cith/packages/core-go/internal/vision"
)

func TestViewImageAfterReply(t *testing.T) {
	setupToolManager(t)
	t.Chdir(t.TempDir())
	cfg := `{"onebot":{"owner":["42"],"targetUserId":[]},"providers":{"test":{"type":"openai","apiKey":"test-key"}},"models":{"chat":{"provider":"test","model":"test","vision":true}}}`
	if err := os.WriteFile("test.json", []byte(cfg), 0600); err != nil || config.LoadConfig("test.json") == nil {
		t.Fatal("加载模型配置失败", err)
	}
	a := &testAdapter{}
	s := session.NewSession(adapter.Space{ID: "42"}, a)
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	path, err := vision.Save(s.Space, buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	step := 0
	s.Agent = fantasy.NewAgent(testModel{stream: func(call fantasy.Call) fantasy.StreamResponse {
		step++
		name, input := "finish_turn", "{}"
		switch step {
		case 1:
			if call.ToolChoice == nil || *call.ToolChoice != fantasy.SpecificToolChoice("send_message") || hasImageData(call.Prompt) {
				t.Fatal("带图消息需要回复时也应先调用 send_message")
			}
			name, input = "send_message", `{"segments":[{"type":"text","data":{"text":"你好"}}]}`
		case 2:
			if a.attempts != 1 || call.ToolChoice == nil || *call.ToolChoice != fantasy.ToolChoiceRequired || hasImageData(call.Prompt) {
				t.Fatal("首次回复成功后应允许选择识图等工具")
			}
			name, input = "view_image", fmt.Sprintf(`{"path":%q,"question":"画了什么"}`, path)
		case 3:
			if call.ToolChoice == nil || *call.ToolChoice != fantasy.ToolChoiceRequired || !hasImageData(call.Prompt) {
				t.Fatal("查看后应收到图片且不再强制回复")
			}
			name, input = "send_message", `{"segments":[{"type":"text","data":{"text":"你好"}}]}`
		case 4:
			if !hasImageData(call.Prompt) {
				t.Fatal("预算内后续请求应保留图片")
			}
		default:
			t.Fatal("出现额外的模型请求")
		}
		return slices.Values([]fantasy.StreamPart{
			{Type: fantasy.StreamPartTypeToolCall, ID: fmt.Sprint(step), ToolCallName: name, ToolCallInput: input},
			{Type: fantasy.StreamPartTypeFinish, FinishReason: fantasy.FinishReasonToolCalls},
		})
	}})
	msg := fmt.Sprintf(`{"message":[{"type":"image","data":{"media":{"localPath":%q}}}]}`, path)
	if _, err := Dispatch(t.Context(), s, userEvent(msg, true)); err != nil || step != 4 || a.attempts != 2 || s.NeedReply || !hasImageData(s.GetMessage()) {
		t.Fatalf("查看并回复失败，步骤 %d，错误 %v", step, err)
	}
}

func hasImageData(msgs []fantasy.Message) bool {
	for _, m := range msgs {
		for _, part := range m.Content {
			if r, ok := fantasy.AsMessagePart[fantasy.ToolResultPart](part); ok {
				if media, ok := fantasy.AsToolResultOutputType[fantasy.ToolResultOutputContentMedia](r.Output); ok && media.MediaType == "image/png" && media.Data != "" {
					return true
				}
			}
		}
	}
	return false
}
