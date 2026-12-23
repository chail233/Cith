package onebot

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/coder/websocket"
)

const path = "/onebot/v11/ws"

type Server struct {
	wsPort int
}

func (server *Server) Start() error {
	mux := http.NewServeMux()
	mux.HandleFunc(path, server.handleWs)
	slog.Info("正在启动 OneBot 服务", "端口", server.wsPort)
	return http.ListenAndServe(":"+strconv.Itoa(server.wsPort), mux)
}

func (server *Server) handleWs(w http.ResponseWriter, r *http.Request) {
	connection, err := websocket.Accept(w, r, nil)
	if err != nil {
		slog.Warn("OneBot 连接握手失败", "错误", err)
		return
	}
	defer connection.CloseNow()
	ctx := r.Context()
	slog.Info("OneBot 客户端已连接")

	for {
		typ, data, err := connection.Read(ctx)
		if err != nil {
			switch websocket.CloseStatus(err) {
			case websocket.StatusNormalClosure, websocket.StatusGoingAway:
				slog.Info("OneBot 客户端已断开连接")
			default:
				slog.Error("读取 OneBot 消息失败", "错误", err)
			}
			return
		}
		if typ != websocket.MessageText {
			continue
		}
		if err := server.handleMessage(data); err != nil {
			slog.Warn("解析 OneBot 消息失败", "错误", err)
		}
	}
}

func (server *Server) handleMessage(data []byte) error {
	var header struct {
		PostType string `json:"post_type"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return err
	}

	switch header.PostType {
	case "message":
		return server.handleChatMessage(data)
	case "notice":
		return server.handleNotice(data)
	case "request":
		return server.handleRequest(data)
	case "meta_event":
		return server.handleMetaEvent(data)
	case "":
		return server.handleResponse(data)
	default:
		return fmt.Errorf("未知的 OneBot 事件类型 %q", header.PostType)
	}
}

func (server *Server) handleChatMessage(data []byte) error {
	var event MessageEvent
	if err := json.Unmarshal(data, &event); err != nil {
		return err
	}
	slog.Debug("收到 OneBot 消息", "类型", event.MessageType)
	return nil
}

func (server *Server) handleNotice(data []byte) error {
	var event NoticeEvent
	if err := json.Unmarshal(data, &event); err != nil {
		return err
	}
	slog.Debug("收到 OneBot 通知", "类型", event.NoticeType)
	return nil
}

func (server *Server) handleRequest(data []byte) error {
	var event RequestEvent
	if err := json.Unmarshal(data, &event); err != nil {
		return err
	}
	slog.Debug("收到 OneBot 请求", "类型", event.RequestType)
	return nil
}

func (server *Server) handleMetaEvent(data []byte) error {
	var event MetaEvent
	if err := json.Unmarshal(data, &event); err != nil {
		return err
	}
	slog.Debug("收到 OneBot 元事件", "类型", event.MetaEventType)
	return nil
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
	return nil
}
