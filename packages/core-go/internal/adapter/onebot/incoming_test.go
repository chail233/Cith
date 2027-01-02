package onebot

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/config"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

type received chan adapter.NormalEvent

func (c received) Run(_ context.Context, event adapter.NormalEvent) { c <- event }

func incomingServer(t *testing.T) (context.Context, *Server, *websocket.Conn, received) {
	t.Helper()
	t.Chdir(t.TempDir())
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	server := newTestServer(t, "")
	events := make(received, 2)
	server.pipeline = events
	endpoint := httptest.NewServer(server.handler(ctx))
	t.Cleanup(endpoint.Close)
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(endpoint.URL, "http")+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(server.workers.Wait)
	t.Cleanup(func() { _ = conn.CloseNow() })
	return ctx, server, conn, events
}

func TestReceiveAttachments(t *testing.T) {
	ctx, server, conn, events := incomingServer(t)
	send := func(group string) {
		t.Helper()
		raw := fmt.Sprintf(`{"post_type":"message","message_type":"group","group_id":%q,"user_id":"2","self_id":"3","message_id":"4","message":[
			{"type":"video","data":{"file_id":"video-id","url":"file:///private","duration":"4"}},
			{"type":"file","data":{"file_id":"file-id","file":"original.pdf","media":{"localPath":"injected"}}},
			{"type":"forward","data":{"id":"9007199254740993"}},
			{"type":"file","data":{"file_id":"missing","path":"injected","name":"empty.txt"}},
			{"type":"text","data":{"text":"后续消息"}}
		]}`, group)
		if err := conn.Write(ctx, websocket.MessageText, []byte(raw)); err != nil {
			t.Fatal(err)
		}
	}
	wait := func() adapter.NormalEvent {
		t.Helper()
		select {
		case event := <-events:
			for _, bad := range []string{"injected", "file:///private", "base64", "video-id", "voice-id", "file-id"} {
				if strings.Contains(event.MessageJSON, bad) {
					t.Fatalf("模型消息泄漏了原始媒体字段 %q", bad)
				}
			}
			return event
		case <-ctx.Done():
			t.Fatal("没有收到归一化消息")
			return adapter.NormalEvent{}
		}
	}
	reply := func(action string, params map[string]string, data any) {
		t.Helper()
		var call struct {
			Action string
			Params map[string]string
			Echo   string
		}
		if err := wsjson.Read(ctx, conn, &call); err != nil {
			t.Fatal(err)
		}
		if call.Action != action || call.Echo == "" || !reflect.DeepEqual(call.Params, params) {
			t.Fatalf("动作参数错误: %+v", call)
		}
		status := "ok"
		if data == nil {
			status = "failed"
		}
		if err := wsjson.Write(ctx, conn, map[string]any{"status": status, "data": data, "echo": call.Echo}); err != nil {
			t.Fatal(err)
		}
	}
	send("999")
	if event := wait(); strings.Contains(event.MessageJSON, "localPath") {
		t.Fatal("未授权会话不应获取媒体或展开转发")
	}
	send("123")
	video := bytes.Repeat([]byte("v"), 64<<10)
	reply("get_file", map[string]string{"file_id": "video-id"}, map[string]any{"base64": base64.StdEncoding.EncodeToString(video)})
	src, err := filepath.Abs("original.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, []byte("pdf"), 0600); err != nil {
		t.Fatal(err)
	}
	reply("get_file", map[string]string{"file_id": "file-id"}, map[string]any{"file": src, "file_name": "report.pdf"})
	reply("get_forward_msg", map[string]string{"id": "9007199254740993"}, json.RawMessage(`{"messages":[
		{"sender":{"user_id":7,"nickname":"甲"},"time":1700000000,"message":[{"type":"text","data":{"text":"#help"}},{"type":"at","data":{"qq":"3"}}]},
		{"sender":{"user_id":8,"nickname":"乙"},"content":[{"type":"record","data":{"file":"voice-id","duration":"2.5"}}]}
	]}`))
	reply("get_record", map[string]string{"file": "voice-id", "out_format": "mp3"}, map[string]string{"base64": "base64://bXAz"})
	reply("get_file", map[string]string{"file_id": "missing"}, nil)
	event := wait()
	if err := os.Remove(src); err != nil {
		t.Fatal(err)
	}
	if len(event.Message) != 5 || server.DecideChat(event, adapter.ChatState{}) == adapter.RequireReply {
		t.Fatalf("转发中的 @ 不应触发直接回复: %s", event.MessageJSON)
	}
	check := func(seg adapter.MessageSegment, kind, ext string, want []byte) {
		t.Helper()
		m, _ := seg.Data["media"].(map[string]any)
		path, _ := m["localPath"].(string)
		if seg.Type != kind || !strings.HasPrefix(path, config.AttachmentsDir+"/") || !strings.HasSuffix(path, ext) {
			t.Fatalf("附件引用错误: %+v", seg)
		}
		got, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("缓存内容错误: %s %v", path, err)
		}
	}
	check(event.Message[0], "video", ".mp4", video)
	check(event.Message[1], "file", ".pdf", []byte("pdf"))
	if event.Message[1].Data["name"] != "report.pdf" || event.Message[3].Data["error"] == nil || event.Message[3].Data["media"] != nil || event.Message[4].Data["text"] != "后续消息" {
		t.Fatalf("附件元数据或失败处理错误: %s", event.MessageJSON)
	}
	var model struct{ Message []adapter.MessageSegment }
	if err := json.Unmarshal([]byte(event.MessageJSON), &model); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(model.Message[2].Data["messages"])
	var nodes []struct {
		Name, ID string
		Message  []adapter.MessageSegment
	}
	if err := json.Unmarshal(raw, &nodes); err != nil || len(nodes) != 2 || nodes[0].Name != "甲" || nodes[0].ID != "7" || nodes[0].Message[0].Data["text"] != "#help" || nodes[1].Name != "乙" || nodes[1].Message[0].Data["duration"] != 2.5 {
		t.Fatalf("转发内容错误: %s", raw)
	}
	check(nodes[1].Message[0], "voice", ".mp3", []byte("mp3"))
}

func TestInlineForward(t *testing.T) {
	in := incoming{allowed: true}
	raw := json.RawMessage(`[{"type":"forward","data":{"content":[{"type":"node","data":{"nickname":"甲","user_id":42,"content":[{"type":"text","data":{"text":"内联"}}]}}]}}]`)
	message, err := normalizeMessage(MessageEvent{Message: raw})
	if err != nil {
		t.Fatal(err)
	}
	in.prepare(t.Context(), message, 0)
	result, _ := json.Marshal(message)
	if !bytes.Contains(result, []byte("内联")) || !bytes.Contains(result, []byte(`"id":"42"`)) {
		t.Fatalf("未展开内联节点: %s", result)
	}
	if got := in.forward(t.Context(), map[string]any{"id": "a"}, maxForwardDepth); got["truncated"] != true {
		t.Fatal("深层转发未截断")
	}
}

func TestAttachmentSources(t *testing.T) {
	t.Chdir(t.TempDir())
	in := incoming{allowed: true}
	ctx := t.Context()
	oversized := in.attachment(ctx, adapter.MessageSegment{Type: "video", Data: map[string]any{"file_id": "large", "file_size": "999999999"}})
	if oversized["error"] == nil || oversized["media"] != nil {
		t.Fatal("已知超限的附件不应发起下载")
	}
	source := filepath.Join(t.TempDir(), "remote.pdf")
	if err := os.WriteFile(source, []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := in.cacheFile(ctx, fileResult{File: source}, false, "remote.pdf", "", source); err == nil {
		t.Fatal("远端 RPC 和聊天段不能指定本机路径")
	}
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "download")
	}))
	defer endpoint.Close()
	old := attachmentClient
	attachmentClient = endpoint.Client()
	defer func() { attachmentClient = old }()
	ref, err := in.cacheFile(ctx, fileResult{URL: endpoint.URL}, false, "a.mp4", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(ref); err != nil || string(data) != "download" {
		t.Fatalf("下载回包中的链接失败: %v", err)
	}
}
