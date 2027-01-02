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
	"strings"
	"testing"
	"time"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/agent/tools"
	"github.com/chail233/Cith/packages/core-go/internal/config"
	"github.com/chail233/Cith/packages/core-go/internal/memory"
	"github.com/chail233/Cith/packages/core-go/internal/pipeline"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func newTestServer(t *testing.T, token string) *Server {
	t.Helper()
	file := filepath.Join(t.TempDir(), "config.json")
	data := fmt.Sprintf(`{
		"onebot":{"token":%q,"owner":["1"], "targetUserId":[], "targetGroupId":["123"]},
		"providers":{"local":{"type":"openai-compatible","baseUrl":"http://localhost:8081/v1"}},
		"models":{"chat":{"provider":"local","model":"test"}}
	}`, token)
	if err := os.WriteFile(file, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	if config.LoadConfig(file) == nil {
		t.Fatal("加载 OneBot 测试配置失败")
	}
	return NewServer(pipeline.NewPipeline())
}

func TestOneBotChannelIsolation(t *testing.T) {
	server := newTestServer(t, "")
	space := adapter.Space{Channel: Channel, From: "user", ID: "1"}
	if access := server.ResolveAccess(space, "1", "昵称"); !access.IsTarget || !access.IsAdmin {
		t.Fatal("OneBot 管理员应能访问自己的会话")
	}
	space.Channel = "other"
	if access := server.ResolveAccess(space, "1", "昵称"); access.IsAdmin || access.IsTarget {
		t.Fatal("其他通道的相同 ID 不应获得 OneBot 的访问权限")
	}
	if server.DecideChat(adapter.NormalEvent{Space: space}, adapter.ChatState{}) != adapter.RecordOnly {
		t.Fatal("其他通道的私聊不应使用 OneBot 的回复规则")
	}
}

func TestHelpReply(t *testing.T) {
	server := newTestServer(t, "")
	httpServer := httptest.NewServer(server.handler(t.Context()))
	defer httpServer.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(httpServer.URL, "http")+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()

	for _, tc := range []struct {
		input, kind, user, group, want string
	}{
		{`{"post_type":"message","message_type":"private","user_id":42,"message":"#help"}`, "private", "42", "", "#help"},
		{`{"post_type":"message","message_type":"private","user_id":1,"message":"#help"}`, "private", "1", "", "#memory-graph"},
		{`{"post_type":"message","message_type":"private","user_id":42,"message":"#memory-graph"}`, "private", "42", "", "无权限"},
		{`{"post_type":"message","message_type":"private","user_id":1,"message":"#memory-graph"}`, "private", "1", "", "长期记忆未启用"},
		{`{"post_type":"message","message_type":"group","user_id":42,"group_id":123,"message":[
			{"type":"at","data":{"qq":"1234"}},
			{"type":"text","data":{"text":"  #he"}},
			{"type":"text","data":{"text":"lp "}}
		]}`, "group", "", "123", "#help"},
		{`{"post_type":"message","message_type":"private","user_id":42,"message":"#"}`, "private", "42", "", "指令格式无效"},
	} {
		if err := conn.Write(ctx, websocket.MessageText, []byte(tc.input)); err != nil {
			t.Fatal(err)
		}
		var reply struct {
			Action string `json:"action"`
			Params struct {
				Kind    string                   `json:"message_type"`
				User    string                   `json:"user_id"`
				Group   string                   `json:"group_id"`
				Message []adapter.MessageSegment `json:"message"`
			} `json:"params"`
		}
		if err := wsjson.Read(ctx, conn, &reply); err != nil {
			t.Fatal(err)
		}
		p := reply.Params
		if reply.Action != "send_msg" || p.Kind != tc.kind || p.User != tc.user || p.Group != tc.group {
			t.Fatalf("回复目标错误: %+v", reply)
		}
		if len(p.Message) != 1 || p.Message[0].Type != "text" {
			t.Fatalf("回复消息段错误: %+v", p.Message)
		}
		if text, _ := p.Message[0].Data["text"].(string); !strings.Contains(text, tc.want) {
			t.Fatalf("回复 %q 缺少 %q", text, tc.want)
		}
	}
}

func TestModelSendLocalFile(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile("test.txt", []byte("文件内容"), 0600); err != nil {
		t.Fatal(err)
	}
	server := newTestServer(t, "")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	httpServer := httptest.NewServer(server.handler(t.Context()))
	defer httpServer.Close()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(httpServer.URL, "http")+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	// 等待服务器完成连接注册。
	if err := conn.Write(ctx, websocket.MessageText, []byte(`{"post_type":"message","message_type":"private","user_id":1,"message":"#help"}`)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := conn.Read(ctx); err != nil {
		t.Fatal(err)
	}
	tool := tools.NewSendMessageTool(server, adapter.Space{From: "user", ID: "1"})
	for _, source := range []string{"missing.txt", "test.txt", filepath.Join(dir, "test.txt")} {
		input, _ := json.Marshal(source)
		res, err := tool.Run(ctx, fantasy.ToolCall{Name: "send_message", Input: fmt.Sprintf(`{"segments":[{"type":"text","data":{"text":"附件"}},{"type":"file","data":{"media":{"localPath":%s}}}]}`, input)})
		wantError := source == "missing.txt"
		if err != nil || res.IsError != wantError {
			t.Fatalf("发送 %s 结果错误: %+v %v", source, res, err)
		}
		if wantError {
			continue
		}
		var reply struct {
			Params struct{ Message []adapter.MessageSegment }
		}
		if err := wsjson.Read(ctx, conn, &reply); err != nil {
			t.Fatal(err)
		}
		msg := reply.Params.Message
		if len(msg) != 2 || msg[0].Data["text"] != "附件" || msg[1].Data["name"] != "test.txt" || msg[1].Data["file"] != "base64://"+base64.StdEncoding.EncodeToString([]byte("文件内容")) || msg[1].Data["media"] != nil {
			t.Fatal("OneBot 应保持消息顺序，文件段只包含文件名和编码后的内容")
		}
	}
}

func TestMemoryGraphCommand(t *testing.T) {
	t.Chdir(t.TempDir())
	server := newTestServer(t, "")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := memory.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer memory.Close()
	httpServer := httptest.NewServer(server.handler(t.Context()))
	defer httpServer.Close()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(httpServer.URL, "http")+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	conn.SetReadLimit(8 << 20)
	for _, input := range []string{
		`{"post_type":"message","message_type":"group","user_id":1,"group_id":123,"message":"#memory-graph"}`,
		`{"post_type":"message","message_type":"private","user_id":1,"message":"#memory-graph"}`,
	} {
		if err := conn.Write(ctx, websocket.MessageText, []byte(input)); err != nil {
			t.Fatal(err)
		}
		var reply struct {
			Action string
			Params struct {
				Kind    string `json:"message_type"`
				User    string `json:"user_id"`
				Group   string `json:"group_id"`
				Message []struct {
					Type string
					Data struct{ Name, File string }
				}
			}
		}
		if err := wsjson.Read(ctx, conn, &reply); err != nil {
			t.Fatal(err)
		}
		p := reply.Params
		if reply.Action != "send_msg" || p.Kind != "private" || p.User != "1" || p.Group != "" {
			t.Fatal("图谱只能私发给发起指令的管理员")
		}
		if len(p.Message) != 1 || p.Message[0].Type != "file" || p.Message[0].Data.Name != "memory-graph.html" {
			t.Fatal("未收到图谱文件")
		}
		payload, ok := strings.CutPrefix(p.Message[0].Data.File, "base64://")
		html, err := base64.StdEncoding.DecodeString(payload)
		if !ok || err != nil || !bytes.Contains(html, []byte("知识图谱")) || !bytes.Contains(html, []byte(`"nodes":[]`)) {
			t.Fatal("文件应为当前空记忆库的离线 HTML 图谱")
		}
	}
}

func TestSingleClientPerAdapter(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	newEndpoint := func(server *Server) (string, <-chan struct{}) {
		done := make(chan struct{}, 4)
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			server.handleWs(t.Context(), w, r)
			done <- struct{}{}
		}))
		t.Cleanup(s.Close)
		return "ws" + strings.TrimPrefix(s.URL, "http") + path, done
	}
	connect := func(url string) *websocket.Conn {
		t.Helper()
		conn, _, err := websocket.Dial(ctx, url, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.CloseNow() })
		return conn
	}
	server := newTestServer(t, "YOUR_TOKEN")
	url, done := newEndpoint(server)
	other, _ := newEndpoint(NewServer(nil))
	first := connect(url)
	connect(other)
	second, resp, err := websocket.Dial(ctx, url, nil)
	if err == nil {
		second.CloseNow()
		t.Fatal("同一适配器接受了第二个客户端")
	}
	if resp == nil || resp.StatusCode != http.StatusConflict {
		t.Fatalf("重复连接应返回 HTTP 409，实际错误为 %v", err)
	}
	first.CloseRead(ctx)
	if err := first.Ping(ctx); err != nil {
		t.Fatalf("原连接不可用: %v", err)
	}
	if err := first.Close(websocket.StatusNormalClosure, ""); err != nil {
		t.Fatal(err)
	}
	// 等待拒绝握手和原连接的处理函数都退出，再发起重连。
	for range 2 {
		select {
		case <-done:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	if server.conn.Load() != nil {
		t.Fatal("断开后仍保留旧连接")
	}
	reconnected := connect(url)
	if err := reconnected.Write(ctx, websocket.MessageText, []byte(`{"post_type":"message","message_type":"private","user_id":42,"message":"#help"}`)); err != nil {
		t.Fatal(err)
	}
	var reply struct{ Action string }
	if err := wsjson.Read(ctx, reconnected, &reply); err != nil || reply.Action != "send_msg" {
		t.Fatalf("重连后未收到回复: %v %v", reply, err)
	}
}

func TestHandshakeAuth(t *testing.T) {
	server := newTestServer(t, "test-token")
	endpoint := httptest.NewServer(server.handler(t.Context()))
	defer endpoint.Close()
	url := "ws" + strings.TrimPrefix(endpoint.URL, "http") + path
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	dial := func(header, query string, want int) {
		t.Helper()
		opts := &websocket.DialOptions{HTTPHeader: make(http.Header)}
		if header != "" {
			opts.HTTPHeader.Set("Authorization", header)
		}
		conn, resp, err := websocket.Dial(ctx, url+query, opts)
		if conn != nil {
			t.Cleanup(func() { conn.CloseNow() })
		}
		if resp == nil || resp.StatusCode != want || (err == nil) != (want == http.StatusSwitchingProtocols) {
			t.Fatalf("期望握手状态 %d，实际响应 %v，错误 %v", want, resp, err)
		}
	}
	dial("", "", http.StatusUnauthorized)
	dial("", "?access_token=wrong", http.StatusUnauthorized)
	dial("Bearer wrong", "?access_token=test-token", http.StatusUnauthorized)
	dial("Bearer test-token", "?access_token=wrong", http.StatusSwitchingProtocols)
	// 已有连接时依然先鉴权，只有通过鉴权的客户端才会得到 409。
	dial("Bearer wrong", "", http.StatusUnauthorized)
	dial("", "?access_token=test-token", http.StatusConflict)
}
