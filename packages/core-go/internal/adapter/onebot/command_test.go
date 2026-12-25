package onebot

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/config"
	"github.com/chail233/Cith/packages/core-go/internal/pipeline"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestHelpReply(t *testing.T) {
	cfg := &config.Config{TargetGroupID: []string{"123"}}
	server := NewServer(cfg, pipeline.NewPipeline(cfg))
	httpServer := httptest.NewServer(http.HandlerFunc(server.handleWs))
	defer httpServer.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	dial := func() *websocket.Conn {
		t.Helper()
		conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(httpServer.URL, "http")+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		return conn
	}
	private := dial()
	defer private.CloseNow()
	group := dial()
	defer group.CloseNow()

	for _, tc := range []struct {
		conn                           *websocket.Conn
		input, kind, user, group, want string
	}{
		{private, `{"post_type":"message","message_type":"private","user_id":42,"message":"#help"}`, "private", "42", "", "#help"},
		{group, `{"post_type":"message","message_type":"group","user_id":42,"group_id":123,"message":[
			{"type":"at","data":{"qq":"1234"}},
			{"type":"text","data":{"text":"  #he"}},
			{"type":"text","data":{"text":"lp "}}
		]}`, "group", "", "123", "#help"},
		{private, `{"post_type":"message","message_type":"private","user_id":42,"message":"#"}`, "private", "42", "", "指令格式无效"},
	} {
		if err := tc.conn.Write(ctx, websocket.MessageText, []byte(tc.input)); err != nil {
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
		if err := wsjson.Read(ctx, tc.conn, &reply); err != nil {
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
