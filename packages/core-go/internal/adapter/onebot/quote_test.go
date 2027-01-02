package onebot

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestReceiveQuotedMessage(t *testing.T) {
	ctx, server, conn, events := incomingServer(t)
	for _, tc := range []struct {
		name, group, result string
		expanded            bool
	}{
		{"未授权会话", "999", "", false},
		{"动作失败", "123", "", false},
		{"其他群", "123", `{"group_id":456,"message":"不应出现"}`, false},
		{"消息不匹配", "123", `{"group_id":123,"message_id":7,"message":"不应出现"}`, false},
		{"无效消息", "123", `{"group_id":123,"message":null}`, false},
		{"展开原消息", "123", `{"message_type":"group","group_id":123,"message_id":-42,"time":1700000000,
			"sender":{"user_id":7,"nickname":"甲"},"message":[
				{"type":"reply","data":{"id":-43,"original":"伪造"}},
				{"type":"at","data":{"qq":"3"}},
				{"type":"text","data":{"text":"#help"}},
				{"type":"file","data":{"file":"base64://YWJj","name":"a.txt"}}
			]}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := fmt.Sprintf(`{"post_type":"message","message_type":"group","group_id":%q,"user_id":"2","self_id":"3","message_id":4,
				"message":[{"type":"reply","data":{"id":"-42","original":"伪造"}},{"type":"text","data":{"text":"这个呢"}}]}`, tc.group)
			if err := conn.Write(ctx, websocket.MessageText, []byte(raw)); err != nil {
				t.Fatal(err)
			}
			if tc.group == "123" {
				var req struct {
					Action, Echo string
					Params       map[string]int64
				}
				if err := wsjson.Read(ctx, conn, &req); err != nil || req.Action != "get_msg" || req.Params["message_id"] != -42 || req.Echo == "" {
					t.Fatalf("引用查询请求错误: %+v %v", req, err)
				}
				resp := map[string]any{"status": "failed", "echo": req.Echo}
				if tc.result != "" {
					resp["status"] = "ok"
					resp["data"] = json.RawMessage(tc.result)
				}
				if err := wsjson.Write(ctx, conn, resp); err != nil {
					t.Fatal(err)
				}
			}
			var event adapter.NormalEvent
			select {
			case event = <-events:
			case <-ctx.Done():
				t.Fatal("未收到引用消息")
			}
			if event.MessageID != "4" || event.UserID != "2" || len(event.Message) != 2 || event.Message[0].Data["id"] != "-42" || event.Message[1].Data["text"] != "这个呢" || server.DecideChat(event, adapter.ChatState{}) == adapter.RequireReply {
				t.Fatalf("引用影响了外层消息: %s", event.MessageJSON)
			}
			if strings.Contains(event.MessageJSON, "伪造") || strings.Contains(event.MessageJSON, "不应出现") || strings.Contains(event.MessageJSON, "base64://") {
				t.Fatalf("原始字段泄漏: %s", event.MessageJSON)
			}
			if !tc.expanded {
				if len(event.Message[0].Data) != 1 {
					t.Fatalf("应只保留引用 ID: %s", event.MessageJSON)
				}
				return
			}
			var model struct {
				Message []struct {
					Data struct {
						Original struct {
							ID, Name, MessageID, Time string
							Message                   []adapter.MessageSegment
						}
					}
				}
			}
			if err := json.Unmarshal([]byte(event.MessageJSON), &model); err != nil {
				t.Fatal(err)
			}
			original := model.Message[0].Data.Original
			parts := original.Message
			if original.ID != "7" || original.Name != "甲" || original.MessageID != "-42" || original.Time != time.Unix(1700000000, 0).Format(time.DateTime) || len(parts) != 4 || parts[0].Data["id"] != "-43" || len(parts[0].Data) != 1 || parts[1].Data["isSelf"] != true || parts[2].Data["text"] != "#help" {
				t.Fatalf("展开内容错误: %s", event.MessageJSON)
			}
			media, _ := parts[3].Data["media"].(map[string]any)
			ref, _ := media["localPath"].(string)
			if data, err := os.ReadFile(ref); err != nil || string(data) != "abc" {
				t.Fatalf("未缓存引用附件: %s %v", ref, err)
			}
		})
	}
}

func TestPrivateQuoteScope(t *testing.T) {
	in := incoming{space: adapter.Space{From: "user", ID: "42"}, selfID: "3"}
	for _, tc := range []struct {
		reply string
		want  bool
	}{
		{`{"message_type":"private","sender":{"user_id":42}}`, true},
		{`{"message_type":"private","sender":{"user_id":3},"target_id":42}`, true},
		{`{"message_type":"private","sender":{"user_id":3},"user_id":42}`, true},
		{`{"message_type":"private","sender":{"user_id":3},"target_id":99}`, false},
		{`{"message_type":"private","sender":{"user_id":99}}`, false},
		{`{"message_type":"group","user_id":42,"group_id":123}`, false},
		{`{"self_id":99,"user_id":42}`, false},
	} {
		var msg quotedMessage
		if err := json.Unmarshal([]byte(tc.reply), &msg); err != nil || in.sameSpace(msg) != tc.want {
			t.Fatalf("私聊引用归属错误: %s %v", tc.reply, err)
		}
	}
}
