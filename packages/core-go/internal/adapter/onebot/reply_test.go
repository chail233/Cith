package onebot

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/agent/tools"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestModelSendMediaReply(t *testing.T) {
	t.Chdir(t.TempDir())
	server := newTestServer(t, "")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	endpoint := httptest.NewServer(server.handler(ctx))
	defer endpoint.Close()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(endpoint.URL, "http")+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	if err := server.WaitConnected(ctx); err != nil {
		t.Fatal(err)
	}

	tool := tools.NewSendMessageTool(server, adapter.Space{Channel: Channel, From: "group", ID: "123"})
	send := func(segments string, wantError bool) {
		t.Helper()
		result, err := tool.Run(ctx, fantasy.ToolCall{Name: "send_message", Input: `{"segments":[` + segments + `]}`})
		if err != nil || result.IsError != wantError {
			t.Fatalf("调用 send_message 结果异常 %s: %+v %v", segments, result, err)
		}
	}
	// 非法组合应整批拒绝，不能在下一次读取时收到半条消息。
	for _, invalid := range []string{
		`{"type":"reply","data":{"id":"12"}}`,
		`{"type":"reply","data":{"id":"12"}},{"type":"text","data":{"text":"  "}}`,
		`{"type":"reply","data":{"id":" "}},{"type":"text","data":{"text":"内容"}}`,
		`{"type":"text","data":{"text":"内容"}},{"type":"reply","data":{"id":"12"}}`,
		`{"type":"reply","data":{"id":"1"}},{"type":"reply","data":{"id":"2"}},{"type":"text","data":{"text":"内容"}}`,
		`{"type":"image","data":{"media":{}}}`,
		`{"type":"image","data":{"file":"file:///example.png"}}`,
		`{"type":"video","data":{"media":{"localPath":"missing.mp4"}}}`,
		`{"type":"video","data":{"media":{"uri":"file:///example.mp4"}}}`,
	} {
		send(invalid, true)
	}

	checkReply := func(body adapter.MessageSegment) {
		t.Helper()
		var frame struct {
			Action string
			Params struct {
				GroupID string `json:"group_id"`
				Message []adapter.MessageSegment
			}
		}
		if err := wsjson.Read(ctx, conn, &frame); err != nil {
			t.Fatal(err)
		}
		expected := []adapter.MessageSegment{
			{Type: "reply", Data: map[string]any{"id": "-123"}},
			body,
		}
		if frame.Action != "send_msg" || frame.Params.GroupID != "123" || !reflect.DeepEqual(frame.Params.Message, expected) {
			t.Fatalf("引用和内容应通过同一条 OneBot 消息发送，实际为 %+v", frame)
		}
	}
	send(`{"type":"reply","data":{"id":"-123"}},{"type":"text","data":{"text":"收到了"}}`, false)
	checkReply(adapter.MessageSegment{Type: "text", Data: map[string]any{"text": "收到了"}})

	for _, kind := range []string{"image", "video"} {
		content := []byte("测试数据-" + kind)
		if err := os.WriteFile(kind, content, 0600); err != nil {
			t.Fatal(err)
		}
		uri := "https://example.org/" + kind + "?k=1&v=2"
		send(fmt.Sprintf(`{"type":%q,"data":{"media":{"localPath":%q,"uri":%q}}}`, kind, kind, uri), true)
		for source, want := range map[string]string{
			fmt.Sprintf(`{"localPath":%q}`, kind): "base64://" + base64.StdEncoding.EncodeToString(content),
			fmt.Sprintf(`{"uri":%q}`, uri):        uri,
		} {
			send(fmt.Sprintf(`{"type":"reply","data":{"id":"-123"}},{"type":%q,"data":{"media":%s}}`, kind, source), false)
			checkReply(adapter.MessageSegment{Type: kind, Data: map[string]any{"file": want}})
		}
	}
}
