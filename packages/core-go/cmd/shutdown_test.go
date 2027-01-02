package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/app"
	"github.com/chail233/Cith/packages/core-go/internal/memory"
	"github.com/chail233/Cith/packages/core-go/internal/session"
	"github.com/coder/websocket"
)

// 在独立进程里关闭全局服务，确保其他测试仍能使用各自的单例。
func TestGracefulShutdown(t *testing.T) {
	mode := flag.Arg(0)
	if mode != "shutdown" && mode != "port-in-use" {
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		for _, scenario := range []string{"shutdown", "port-in-use"} {
			t.Run(scenario, func(t *testing.T) {
				cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestGracefulShutdown$", "-test.timeout=25s", "--", scenario)
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("退出测试失败 %v\n%s", err, out)
				}
			})
		}
		return
	}
	t.Chdir(t.TempDir())
	timeout, stop := context.WithTimeout(t.Context(), 15*time.Second)
	defer stop()
	started := make(chan struct{}, 1)
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case started <- struct{}{}:
		case <-timeout.Done():
			return
		}
		select {
		case <-r.Context().Done():
		case <-timeout.Done():
		}
	}))
	defer model.Close()
	listener, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	data := fmt.Sprintf(`{"owner":["42"],"targetGroupId":["123"],"wsPort":%d,"selfId":"99","llmTimeout":60000,
 "providers":{"local":{"type":"openai-compatible","baseUrl":"%s/v1"}},
 "models":{"chat":{"provider":"local","model":"test"}}}`, port, model.URL)
	if err := os.WriteFile("test.json", []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if mode == "port-in-use" {
		defer listener.Close()
		err := app.NewRuntime("test.json").Run(timeout)
		var op *net.OpError
		if !errors.As(err, &op) || op.Op != "listen" || timeout.Err() != nil {
			t.Fatalf("监听失败后应立即退出并返回监听错误，得到 %v", err)
		}
		if _, ok := adapter.Get("onebot"); ok || memory.Ready() {
			t.Fatal("监听失败后未释放适配器或长期记忆")
		}
		return
	}
	listener.Close()
	ctx, cancel := context.WithCancel(timeout)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- app.NewRuntime("test.json").Run(ctx) }()
	var conn *websocket.Conn
	for {
		conn, _, err = websocket.Dial(timeout, fmt.Sprintf("ws://127.0.0.1:%d/onebot/v11/ws", port), nil)
		if err == nil {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("启动失败 %v", err)
		case <-timeout.Done():
			t.Fatal(timeout.Err())
		case <-time.After(20 * time.Millisecond):
		}
	}
	defer conn.CloseNow()
	msg := `{"post_type":"message","message_type":"group","message_id":1,"group_id":123,"self_id":99,"user_id":42,"message":[{"type":"at","data":{"qq":"99"}},{"type":"text","data":{"text":"还没回复"}}]}`
	if err := conn.Write(timeout, websocket.MessageText, []byte(msg)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-timeout.Done():
		t.Fatal("模型请求未启动")
	}
	cancel()
	if _, _, err := conn.Read(timeout); websocket.CloseStatus(err) != websocket.StatusGoingAway {
		t.Fatalf("未收到正常退出帧 %v", err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-timeout.Done():
		t.Fatal("未能取消正在进行的模型请求")
	}
	if memory.Ready() {
		t.Fatal("长期记忆未关闭")
	}
	var restored session.Manager
	if err := restored.Load(t.Context(), ".cith/sessions"); err != nil {
		t.Fatal(err)
	}
	s := restored.GetSession(adapter.Space{Channel: "onebot", From: "group", ID: "123"}, nil)
	if !s.NeedReply || len(s.GetMessage()) != 1 {
		t.Fatal("退出时丢失了待回复消息")
	}
}
