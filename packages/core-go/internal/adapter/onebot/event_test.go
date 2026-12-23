package onebot

import (
	"encoding/json"
	"testing"
)

func parseAs[T any](t *testing.T, data string) T {
	t.Helper()
	var server Server
	if err := server.handleMessage([]byte(data)); err != nil {
		t.Fatal(err)
	}
	var event T
	if err := json.Unmarshal([]byte(data), &event); err != nil {
		t.Fatal(err)
	}
	return event
}

func TestMessageEvent(t *testing.T) {
	group := parseAs[MessageEvent](t, `{
        "post_type":"message","message_type":"group","self_id":123,
        "group_id":"456","user_id":9007199254740993,"message_id":-12,
        "sender":{"nickname":"小明","role":"member"},
        "message":[{"type":"at","data":{"qq":"123"}},{"type":"text","data":{"text":"你好"}}]
    }`)
	if group.GroupID != "456" || group.UserID != "9007199254740993" || group.MessageID != "-12" || group.Sender.Nickname != "小明" {
		t.Fatalf("群消息字段错误: %+v", group)
	}
	segments, err := group.Segments()
	if err != nil || len(segments) != 2 || segments[0].Type != "at" || string(segments[1].Data) != `{"text":"你好"}` {
		t.Fatalf("消息段错误: %v %v", segments, err)
	}

	private := parseAs[MessageEvent](t, `{"post_type":"message","message_type":"private","message":"你好"}`)
	if _, err := private.Segments(); err == nil || string(private.Message) != `"你好"` {
		t.Fatal("字符串消息应原样保留，不能当作数组解析")
	}
}

func TestEvents(t *testing.T) {
	notice := parseAs[NoticeEvent](t, `{"post_type":"notice","notice_type":"group_recall","operator_id":12,"message_id":"34"}`)
	if notice.OperatorID != "12" || notice.MessageID != "34" {
		t.Fatal("群撤回通知字段错误")
	}
	request := parseAs[RequestEvent](t, `{"post_type":"request","request_type":"group","sub_type":"invite","flag":"abc"}`)
	if request.SubType != "invite" || request.Flag != "abc" {
		t.Fatal("群邀请字段错误")
	}
	heartbeat := parseAs[MetaEvent](t, `{"post_type":"meta_event","meta_event_type":"heartbeat","status":{"online":true},"interval":5000}`)
	if heartbeat.Status == nil || !heartbeat.Status.Online || heartbeat.Interval != 5000 {
		t.Fatal("心跳状态错误")
	}
}

func TestActionResponse(t *testing.T) {
	for _, data := range []string{
		`{"status":"async","retcode":1,"echo":"a"}`,
		`{"status":"ok","retcode":0,"echo":123,"data":[1,2]}`,
		`{"status":"failed","retcode":100,"echo":{"id":1}}`,
	} {
		response := parseAs[ActionResponse](t, data)
		var fields map[string]json.RawMessage
		if err := json.Unmarshal([]byte(data), &fields); err != nil {
			t.Fatal(err)
		}
		if string(response.Echo) != string(fields["echo"]) || string(response.Data) != string(fields["data"]) {
			t.Fatal("回执未保留原始字段")
		}
	}
}

func TestRejectInvalidMessage(t *testing.T) {
	var server Server
	for _, data := range []string{
		`{`, `null`, `{}`, `{"post_type":"unknown","status":"ok"}`,
		`{"post_type":"message","sender":123}`,
		`{"post_type":"notice","duration":"bad"}`,
		`{"post_type":"request","flag":123}`,
		`{"post_type":"meta_event","interval":"bad"}`,
		`{"status":"ok","retcode":"bad"}`,
		`{"post_type":"message","user_id":1.5}`,
	} {
		if err := server.handleMessage([]byte(data)); err == nil {
			t.Errorf("未拒绝异常消息 %s", data)
		}
	}
}
