package onebot

import (
	"context"
	"encoding/base64"
	"encoding/json"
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
		`{"type":"voice","data":{"media":{}}}`,
		`{"type":"voice","data":{"media":{"uri":"file:///example.mp3"}}}`,
		`{"type":"mention","data":{"id":"someone"}}`,
		`{"type":"forward","data":{"messageIds":[]}}`,
		`{"type":"forward","data":{"messageIds":["1"," "]}}`,
		`{"type":"forward","data":{"messageIds":[123]}}`,
		`{"type":"link_card","data":{"title":" ","url":"https://example.org"}}`,
		`{"type":"link_card","data":{"title":"测试","url":"javascript:alert(1)"}}`,
		`{"type":"text","data":{"text":"不能提前发出"}},{"type":"link_card","data":{"title":"测试","url":"https://example.org","image":"file:///cover"}}`,
		`{"type":"reply","data":{"id":"1"}},{"type":"forward","data":{"messageIds":["2"]}}`,
		`{"type":"forward","data":{"messageIds":["2"]}},{"type":"reply","data":{"id":"1"}},{"type":"text","data":{"text":"内容"}}`,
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

func TestSendMixedReply(t *testing.T) {
	t.Chdir(t.TempDir())
	ctx, server, conn := actionServer(t)
	audio := []byte("测试语音")
	if err := os.WriteFile("voice.mp3", audio, 0600); err != nil {
		t.Fatal(err)
	}
	tool := tools.NewSendMessageTool(server, adapter.Space{Channel: Channel, From: "group", ID: "123"})
	result, err := tool.Run(ctx, fantasy.ToolCall{Name: "send_message", Input: `{"segments":[
		{"type":"reply","data":{"id":"-1"}},
		{"type":"mention","data":{"id":"42"}},
		{"type":"text","data":{"text":"看看这些"}},
		{"type":"voice","data":{"media":{"localPath":"voice.mp3"}}},
		{"type":"voice","data":{"media":{"uri":"https://example.org/a.mp3"}}},
		{"type":"forward","data":{"messageIds":["-2","3"]}},
		{"type":"link_card","data":{"title":"读 \"Go\"","url":"https://example.org/?a=1&b=2","description":"简介","image":"https://example.org/cover.png"}},
		{"type":"mention","data":{"id":"all"}}
	]}`})
	if err != nil || result.IsError {
		t.Fatalf("发送混合消息失败: %+v %v", result, err)
	}
	read := func(action string) []adapter.MessageSegment {
		t.Helper()
		var frame struct {
			Action string
			Echo   json.RawMessage
			Params struct {
				Kind     string `json:"message_type"`
				Group    string `json:"group_id"`
				Message  []adapter.MessageSegment
				Messages []adapter.MessageSegment
			}
		}
		if err := wsjson.Read(ctx, conn, &frame); err != nil {
			t.Fatal(err)
		}
		p := frame.Params
		if frame.Action != action || frame.Echo != nil || p.Kind != "group" || p.Group != "123" {
			t.Fatalf("发送动作错误: %+v", frame)
		}
		if action == "send_forward_msg" && p.Message == nil {
			return p.Messages
		}
		return p.Message
	}
	check := func(action string, want ...adapter.MessageSegment) {
		t.Helper()
		if got := read(action); !reflect.DeepEqual(got, want) {
			t.Fatalf("期望 %+v，收到 %+v", want, got)
		}
	}
	check("send_msg",
		adapter.MessageSegment{Type: "reply", Data: map[string]any{"id": "-1"}},
		adapter.MessageSegment{Type: "at", Data: map[string]any{"qq": "42"}},
		adapter.MessageSegment{Type: "text", Data: map[string]any{"text": "看看这些"}},
	)
	for _, file := range []string{"base64://" + base64.StdEncoding.EncodeToString(audio), "https://example.org/a.mp3"} {
		check("send_msg", adapter.MessageSegment{Type: "record", Data: map[string]any{"file": file}})
	}
	check("send_forward_msg",
		adapter.MessageSegment{Type: "node", Data: map[string]any{"id": "-2"}},
		adapter.MessageSegment{Type: "node", Data: map[string]any{"id": "3"}},
	)
	card := read("send_msg")
	if len(card) != 1 || card[0].Type != "json" {
		t.Fatalf("链接卡片应单独发送: %+v", card)
	}
	var body struct {
		App, View string
		Meta      struct{ News map[string]string }
	}
	raw, _ := card[0].Data["data"].(string)
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"title": `读 "Go"`, "desc": "简介", "jumpUrl": "https://example.org/?a=1&b=2", "preview": "https://example.org/cover.png"}
	if body.App != "com.tencent.structmsg" || body.View != "news" || !reflect.DeepEqual(body.Meta.News, want) {
		t.Fatalf("链接卡片内容错误: %+v", body)
	}
	check("send_msg", adapter.MessageSegment{Type: "at", Data: map[string]any{"qq": "all"}})
}

func TestPrivateForward(t *testing.T) {
	space := adapter.Space{Channel: Channel, From: "user", ID: "42"}
	if _, err := replyActions(space, []adapter.MessageSegment{{Type: "mention", Data: map[string]any{"id": "all"}}}); err == nil {
		t.Fatal("私聊不应允许 @ 全体")
	}
	actions, err := replyActions(space, []adapter.MessageSegment{{Type: "forward", Data: map[string]any{"messageIds": []string{"123"}}}})
	if err != nil || len(actions) != 1 || actions[0].Action != "send_forward_msg" {
		t.Fatalf("生成私聊转发动作失败: %+v %v", actions, err)
	}
	p := actions[0].Params
	if p["message_type"] != "private" || p["user_id"] != "42" || p["group_id"] != nil || p["message"] != nil || p["messages"] == nil {
		t.Fatalf("私聊转发参数错误: %+v", p)
	}
}
