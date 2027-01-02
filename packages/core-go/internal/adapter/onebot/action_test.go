package onebot

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func actionServer(t *testing.T) (context.Context, *Server, *websocket.Conn) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)
	server := newTestServer(t, "")
	endpoint := httptest.NewServer(server.handler(ctx))
	t.Cleanup(endpoint.Close)
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(endpoint.URL, "http")+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = conn.CloseNow()
		server.workers.Wait()
	})
	if err := server.WaitConnected(ctx); err != nil {
		t.Fatal(err)
	}
	return ctx, server, conn
}

type actionResult struct {
	response *ActionResponse
	err      error
}

func startAction(t *testing.T, ctx context.Context, server *Server, conn *websocket.Conn, file string) (string, <-chan actionResult) {
	t.Helper()
	done := make(chan actionResult, 1)
	go func() {
		response, err := server.CallAction(ctx, "get_image", map[string]string{"file": file})
		done <- actionResult{response, err}
	}()
	var request struct {
		Action string
		Params map[string]string
		Echo   string
	}
	if err := wsjson.Read(ctx, conn, &request); err != nil {
		t.Fatal(err)
	}
	if request.Action != "get_image" || request.Params["file"] != file || request.Echo == "" {
		t.Fatalf("动作请求错误: %+v", request)
	}
	return request.Echo, done
}

func TestCallActionConcurrent(t *testing.T) {
	ctx, server, conn := actionServer(t)
	first, a := startAction(t, ctx, server, conn, "a")
	second, b := startAction(t, ctx, server, conn, "b")
	if first == second {
		t.Fatal("并发动作的 echo 重复")
	}
	for _, frame := range []map[string]any{
		{"echo": first, "status": "async", "retcode": 1},
		{"echo": second, "status": "failed", "retcode": 100, "wording": "找不到图片"},
		{"echo": second, "status": "ok"},
		{"echo": first, "status": "ok", "data": "a.png"},
	} {
		if err := wsjson.Write(ctx, conn, frame); err != nil {
			t.Fatal(err)
		}
	}
	if got := <-a; got.err != nil || string(got.response.Data) != `"a.png"` {
		t.Fatalf("未收到第一个动作的最终结果: %+v", got)
	}
	if got := <-b; got.err == nil || !strings.Contains(got.err.Error(), "找不到图片") || got.response == nil || got.response.RetCode != 100 {
		t.Fatalf("第二个动作应返回原始失败回包和错误: %+v", got)
	}
}

func TestCallActionCancel(t *testing.T) {
	ctx, server, conn := actionServer(t)
	callCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	old, a := startAction(t, callCtx, server, conn, "a")
	current, b := startAction(t, ctx, server, conn, "b")
	cancel()
	if got := <-a; !errors.Is(got.err, context.Canceled) {
		t.Fatalf("取消动作失败: %+v", got)
	}
	for _, echo := range []string{old, current} {
		if err := wsjson.Write(ctx, conn, map[string]any{"echo": echo, "status": "ok", "data": echo}); err != nil {
			t.Fatal(err)
		}
	}
	if got := <-b; got.err != nil || string(got.response.Data) != `"`+current+`"` {
		t.Fatalf("迟到的回包影响了其他动作: %+v", got)
	}
}

func TestCallActionCleanup(t *testing.T) {
	ctx, server, _ := actionServer(t)
	if _, err := server.CallAction(ctx, "get_image", make(chan int)); err == nil {
		t.Fatal("应拒绝无法序列化的参数")
	}
	short, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	if _, err := server.CallAction(short, "get_status", nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("等待回包应超时: %v", err)
	}
	server.pendingMu.Lock()
	defer server.pendingMu.Unlock()
	if len(server.pending) != 0 {
		t.Fatal("调用失败后仍有未清理的请求")
	}
}

func TestCallActionDisconnect(t *testing.T) {
	ctx, server, conn := actionServer(t)
	_, a := startAction(t, ctx, server, conn, "a")
	_, b := startAction(t, ctx, server, conn, "b")
	_ = conn.CloseNow()
	for _, done := range []<-chan actionResult{a, b} {
		if got := <-done; got.err == nil || ctx.Err() != nil || got.response != nil {
			t.Fatalf("断线应立即结束等待: %+v", got)
		}
	}
	if _, err := server.CallAction(ctx, "get_status", nil); err == nil {
		t.Fatal("未连接时应拒绝调用")
	}
}
