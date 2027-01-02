package onebot

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
)

type recordingPipeline struct {
	events []adapter.NormalEvent
}

func (p *recordingPipeline) Run(_ context.Context, event adapter.NormalEvent) {
	p.events = append(p.events, event)
}

func TestChatMessagePipeline(t *testing.T) {
	pipeline := &recordingPipeline{}
	server := NewServer(pipeline)
	for _, input := range []string{
		`{"message_type":"private","user_id":42,"message_id":"1","message":"你好"}`,
		`{"message_type":"group","group_id":"123","user_id":42,"message_id":-2,"time":1700000000,
		  "self_id":9007199254740993,"sender":{"nickname":"小明"},"message":[
		    {"type":"at","data":{"qq":9007199254740993}},
		    {"type":"text","data":{"text":"看看"}},
		    {"type":"image","data":{"url":"file:///unexpected.png","summary":"图片"}},
		    {"type":"reply","data":{"id":-1}},
		    {"type":"record","data":{"duration":"3"}}
		  ]}`,
		`{"message_type":"private","user_id":42,"message":[]}`,
	} {
		// 每条消息的异步回调完成后再检查下一条。
		if err := server.handleChatMessage(t.Context(), []byte(input)); err != nil {
			t.Fatal(err)
		}
		server.workers.Wait()
	}
	events := pipeline.events
	if len(events) != 2 {
		t.Fatalf("期望收到两条非空消息，实际收到 %d 条", len(events))
	}
	private, group := events[0], events[1]
	for _, event := range events {
		var payload struct {
			Name      string
			ID        string
			Time      string
			MessageID string
			Message   []adapter.MessageSegment
		}
		if err := json.Unmarshal([]byte(event.MessageJSON), &payload); err != nil {
			t.Fatal(err)
		}
		if payload.ID != event.UserID || payload.Name != event.NickName || payload.MessageID != event.MessageID ||
			payload.Time == "" || len(payload.Message) != len(event.Message) || payload.Message[0].Type != event.Message[0].Type {
			t.Fatalf("模型消息与归一化事件不一致: %s", event.MessageJSON)
		}
		if event.Space.From == "group" && payload.Time != time.Unix(1700000000, 0).Format(time.DateTime) {
			t.Fatalf("群消息未使用事件时间: %s", payload.Time)
		}
	}
	if private.Space != (adapter.Space{Channel: "onebot", From: "user", ID: "42"}) ||
		len(private.Message) != 1 || private.Message[0].Data["text"] != "你好" {
		t.Fatalf("私聊消息转换错误: %+v", private)
	}
	if group.Space != (adapter.Space{Channel: "onebot", From: "group", ID: "123"}) ||
		group.UserID != "42" || group.NickName != "小明" || group.MessageID != "-2" || group.Adapter != server {
		t.Fatalf("群聊元数据错误: %+v", group)
	}
	m := group.Message
	if len(m) != 5 || m[0].Type != "mention" || m[0].Data["isSelf"] != true ||
		m[1].Data["text"] != "看看" || m[2].Data["alt"] != "图片" ||
		m[3].Data["id"] != "-1" || m[4].Type != "voice" || m[4].Data["duration"] != 3.0 {
		t.Fatalf("群聊消息段转换错误: %+v", m)
	}
}

func TestOneBotImage(t *testing.T) {
	t.Chdir(t.TempDir())
	server := newTestServer(t, "")
	p := &recordingPipeline{}
	server.pipeline = p
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 3, 3))); err != nil {
		t.Fatal(err)
	}
	for _, group := range []string{"999", "123"} {
		input := fmt.Sprintf(`{"message_type":"group","group_id":%q,"user_id":42,"message":[{"type":"image","data":{"file":"base64://%s","summary":"截图","media":{"localPath":"injected"}}}]}`, group, base64.StdEncoding.EncodeToString(buf.Bytes()))
		if err := server.handleChatMessage(t.Context(), []byte(input)); err != nil {
			t.Fatal(err)
		}
		server.workers.Wait()
	}
	if len(p.events) != 2 || strings.Contains(p.events[0].MessageJSON, "localPath") {
		t.Fatal("未授权会话不应保存图片")
	}
	event := p.events[1]
	if strings.Contains(event.MessageJSON, "base64") || strings.Contains(event.MessageJSON, "injected") || !strings.Contains(event.MessageJSON, "localPath") {
		t.Fatal("模型消息应只包含受信任的图片引用", event.MessageJSON)
	}
	media := event.Message[0].Data["media"].(map[string]any)
	data, err := os.ReadFile(media["localPath"].(string))
	if err != nil || !bytes.Equal(data, buf.Bytes()) {
		t.Fatal("图片缓存失败", err)
	}
}

func parseAs[T any](t *testing.T, data string) T {
	t.Helper()
	var server Server
	if err := server.handleMessage(t.Context(), []byte(data)); err != nil {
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
		if err := server.handleMessage(t.Context(), []byte(data)); err == nil {
			t.Errorf("未拒绝异常消息 %s", data)
		}
	}
}
