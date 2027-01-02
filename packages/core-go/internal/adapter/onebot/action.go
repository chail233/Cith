package onebot

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/coder/websocket/wsjson"
)

const actionTimeout = 10 * time.Second

func (server *Server) CallAction(ctx context.Context, action string, params any) (*ActionResponse, error) {
	if strings.TrimSpace(action) == "" {
		return nil, fmt.Errorf("OneBot 动作名不能为空")
	}
	ctx, cancel := context.WithTimeout(ctx, actionTimeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	echo := rand.Text()
	result := make(chan *ActionResponse, 1)
	// 获取连接和登记请求与断线清理互斥，避免漏掉刚登记的请求。
	server.pendingMu.Lock()
	conn := server.conn.Load()
	if conn == nil {
		server.pendingMu.Unlock()
		return nil, fmt.Errorf("OneBot 未连接")
	}
	server.pending[echo] = result
	server.pendingMu.Unlock()
	defer server.takePending(echo)

	if params == nil {
		params = struct{}{}
	}
	request := map[string]any{"action": action, "params": params, "echo": echo}
	if err := wsjson.Write(ctx, conn, request); err != nil {
		return nil, fmt.Errorf("发送 OneBot 动作 %s 失败: %w", action, err)
	}

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case response := <-result:
		if response == nil {
			return nil, fmt.Errorf("等待 OneBot 动作 %s 时连接已断开", action)
		}
		if response.Status != "ok" || response.RetCode != 0 {
			reason := response.Wording
			if reason == "" {
				reason = response.Message
			}
			return response, fmt.Errorf("OneBot 动作 %s 失败 (retcode=%d): %s", action, response.RetCode, reason)
		}
		return response, nil
	}
}

func (server *Server) takePending(echo string) chan *ActionResponse {
	server.pendingMu.Lock()
	defer server.pendingMu.Unlock()
	result := server.pending[echo]
	delete(server.pending, echo)
	return result
}

func (server *Server) handleResponse(data []byte) error {
	var response ActionResponse
	if err := json.Unmarshal(data, &response); err != nil {
		return err
	}
	if response.Status == "" {
		return fmt.Errorf("缺少事件类型或动作状态")
	}
	slog.Debug("收到 OneBot 动作回执", "状态", response.Status, "返回码", response.RetCode)
	// NapCat 可能先返回 async，最终结果会沿用同一个 echo。
	var echo string
	if response.Status == "async" || json.Unmarshal(response.Echo, &echo) != nil || echo == "" {
		return nil
	}
	if result := server.takePending(echo); result != nil {
		response.localPeer = server.localPeer
		result <- &response
	}
	return nil
}

func (server *Server) disconnect() {
	server.pendingMu.Lock()
	defer server.pendingMu.Unlock()
	server.conn.Store(nil)
	for _, result := range server.pending {
		close(result)
	}
	clear(server.pending)
}
