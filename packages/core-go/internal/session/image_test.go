package session

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"strings"
	"testing"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/vision"
)

func TestImageSnapshot(t *testing.T) {
	s := &Session{}
	s.AppendMessage(fantasy.NewUserMessage("后台任务完成", fantasy.FilePart{MediaType: "image/png", Data: make([]byte, 1<<20)}),
		fantasy.Message{Role: fantasy.MessageRoleTool, Content: []fantasy.MessagePart{
			fantasy.ToolResultPart{ToolCallID: "image", Output: fantasy.ToolResultOutputContentMedia{MediaType: "image/png", Data: strings.Repeat("A", 1<<20), Text: "图片来源：example.png"}},
		}})
	first, _, _, _ := s.PrepareMessages()
	second, _, _, _ := s.PrepareMessages()
	if n := estimateTokens(first); n > 100_000 {
		t.Fatalf("图片字节被当成了文本，估计 token 数 %d", n)
	}
	if file, ok := fantasy.AsMessagePart[fantasy.FilePart](first[0].Content[1]); !ok || len(file.Data) == 0 {
		t.Fatal("首次请求缺少后台图片")
	}
	if _, ok := fantasy.AsMessagePart[fantasy.FilePart](second[0].Content[1]); !ok {
		t.Fatal("预算内应保留后台图片")
	}
	r := second[1].Content[0].(fantasy.ToolResultPart)
	if media, ok := fantasy.AsToolResultOutputType[fantasy.ToolResultOutputContentMedia](r.Output); !ok || media.Data == "" {
		t.Fatal("预算内应保留工具图片")
	}
}

func TestCompactImages(t *testing.T) {
	t.Chdir(t.TempDir())
	s := &Session{}
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	data := base64.StdEncoding.EncodeToString(buf.Bytes())
	call := func(id string) fantasy.Message {
		return fantasy.Message{Role: fantasy.MessageRoleAssistant, Content: []fantasy.MessagePart{
			fantasy.ToolCallPart{ToolCallID: id, ToolName: "view_image", Input: "{}"},
		}}
	}
	result := func(id, text string) fantasy.Message {
		return fantasy.Message{Role: fantasy.MessageRoleTool, Content: []fantasy.MessagePart{
			fantasy.ToolResultPart{ToolCallID: id, Output: fantasy.ToolResultOutputContentMedia{MediaType: "image/png", Data: data, Text: text}},
		}}
	}
	s.AppendMessage(
		fantasy.NewUserMessage("后台任务完成", fantasy.FilePart{MediaType: "image/png", Data: buf.Bytes()}),
		call("old"), result("old", "图片来源：original.png"),
		call("mcp"), result("mcp", "截图说明"),
		call("new"), result("new", "图片来源：latest.png"),
	)
	s.compactIfNeeded(estimateTokens(s.messages))
	snapshot := s.GetMessage()
	s.compactIfNeeded(1)
	if _, ok := snapshot[0].Content[1].(fantasy.FilePart); !ok {
		t.Fatal("折叠修改了先前的快照")
	}
	checkMedia := func(m fantasy.Message) {
		t.Helper()
		r := m.Content[0].(fantasy.ToolResultPart)
		if out, ok := r.Output.(fantasy.ToolResultOutputContentMedia); !ok || out.Data != data {
			t.Fatal("快照或最近一批图片被折叠")
		}
	}
	checkMedia(snapshot[2])
	checkMedia(s.messages[6])
	old := s.messages[2].Content[0].(fantasy.ToolResultPart)
	if out, ok := old.Output.(fantasy.ToolResultOutputContentText); !ok || old.ToolCallID != "old" || !strings.Contains(out.Text, "original.png") {
		t.Fatal("折叠后应保留工具配对及原始路径")
	}
	mcp := s.messages[4].Content[0].(fantasy.ToolResultPart).Output.(fantasy.ToolResultOutputContentText).Text
	if !strings.Contains(mcp, "截图说明") {
		t.Fatal("丢失 MCP 附带文本")
	}
	for _, text := range []string{s.messages[0].Content[1].(fantasy.TextPart).Text, mcp} {
		_, path, ok := strings.Cut(text, "图片来源：")
		path, _, _ = strings.Cut(path, "\n")
		got, err := vision.Read(s.Space, path)
		if !ok || err != nil || !bytes.Equal(got, buf.Bytes()) {
			t.Fatalf("折叠后的路径无法回读：%q %v", text, err)
		}
	}
}

func TestFoldImageFailure(t *testing.T) {
	t.Chdir(t.TempDir())
	s := &Session{}
	for _, part := range []fantasy.MessagePart{
		fantasy.FilePart{MediaType: "image/png", Data: []byte("无效图片")},
		fantasy.ToolResultPart{Output: fantasy.ToolResultOutputContentMedia{MediaType: "image/png", Data: "invalid!"}},
	} {
		if next := s.foldPart(part); next != nil {
			t.Fatal("图片无法保存时应保留原消息")
		}
	}
}
