package onebot

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/config"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

const (
	Channel = "onebot"
	path    = "/onebot/v11/ws"
)

type Server struct {
	workers  sync.WaitGroup
	pipeline adapter.Pipeline
	occupied atomic.Bool
	conn     atomic.Pointer[websocket.Conn]
	readyMu  sync.Mutex
	ready    chan struct{}
}

func NewServer(pipeline adapter.Pipeline) *Server {
	return &Server{pipeline: pipeline}
}

// WaitConnected 让主动唤醒等待客户端连接，多个等待者共用一次连接通知。
func (server *Server) WaitConnected(ctx context.Context) error {
	server.readyMu.Lock()
	if server.conn.Load() != nil {
		server.readyMu.Unlock()
		return nil
	}
	if server.ready == nil {
		server.ready = make(chan struct{})
	}
	ready := server.ready
	server.readyMu.Unlock()
	select {
	case <-ready:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (server *Server) Start(parent context.Context) error {
	cfg := config.Get()
	if cfg == nil {
		return fmt.Errorf("尚未加载 OneBot 配置")
	}
	mux := http.NewServeMux()
	ctx, cancel := context.WithCancel(parent)
	mux.HandleFunc(path, server.handler(ctx))
	httpServer := &http.Server{Addr: ":" + strconv.Itoa(cfg.OneBot.WSPort), Handler: mux}
	done := make(chan struct{})
	context.AfterFunc(ctx, func() {
		defer close(done)
		// HTTP Shutdown 不负责已升级的 WebSocket，需要单独发送关闭帧。
		if err := httpServer.Shutdown(context.Background()); err != nil {
			slog.Warn("关闭 OneBot 监听失败", "错误", err)
		}
		if conn := server.conn.Load(); conn != nil {
			_ = conn.Close(websocket.StatusGoingAway, "服务正在退出")
		}
	})
	slog.Info("正在启动 OneBot 服务", "端口", cfg.OneBot.WSPort)
	err := httpServer.ListenAndServe()
	cancel()
	<-done
	server.workers.Wait()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func (server *Server) Capabilities() fantasy.ToolInfo {
	return adapter.ReplyCapabilities(
		adapter.TextCap(),
		adapter.ImageCap(),
		adapter.VideoCap(),
		adapter.FileCap(),
		adapter.ReplyCap(),
	)
}

func (server *Server) SendReply(space adapter.Space, message []adapter.MessageSegment) error {
	conn := server.conn.Load()
	if conn == nil {
		return fmt.Errorf("OneBot 未连接")
	}
	params := map[string]any{}
	switch space.From {
	case "user":
		params["message_type"] = "private"
		params["user_id"] = space.ID
	case "group":
		params["message_type"] = "group"
		params["group_id"] = space.ID
	default:
		return fmt.Errorf("未知的 OneBot 会话类型 %q", space.From)
	}
	segments, err := replySegments(message)
	if err != nil {
		return err
	}
	params["message"] = segments
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return wsjson.Write(ctx, conn, map[string]any{"action": "send_msg", "params": params})
}

func authorized(r *http.Request, token string) bool {
	token = strings.TrimSpace(token)
	if token == "" || strings.HasPrefix(strings.ToLower(token), "your_") {
		return true
	}

	// Bearer 优先，避免错误的请求头被查询参数覆盖。
	scheme, candidate, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if !strings.EqualFold(scheme, "Bearer") {
		candidate = r.URL.Query().Get("access_token")
	}
	given := sha256.Sum256([]byte(strings.TrimSpace(candidate)))
	expected := sha256.Sum256([]byte(token))
	return subtle.ConstantTimeCompare(given[:], expected[:]) == 1
}

// 消息处理沿用服务上下文，单次 WebSocket 断线不取消已接收的消息。
func (server *Server) handler(ctx context.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { server.handleWs(ctx, w, r) }
}

func (server *Server) handleWs(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	server.workers.Add(1)
	defer server.workers.Done()
	cfg := config.Get()
	if cfg == nil {
		http.Error(w, "尚未加载 OneBot 配置", http.StatusServiceUnavailable)
		return
	}
	if !authorized(r, cfg.OneBot.Token) {
		w.Header().Set("WWW-Authenticate", "Bearer")
		http.Error(w, "OneBot 鉴权失败", http.StatusUnauthorized)
		slog.Warn("OneBot 握手鉴权失败，已拒绝连接", "来源", r.RemoteAddr)
		return
	}
	if !server.occupied.CompareAndSwap(false, true) {
		http.Error(w, "该 OneBot 适配器已有客户端连接", http.StatusConflict)
		return
	}
	defer server.occupied.Store(false)

	connection, err := websocket.Accept(w, r, nil)
	if err != nil {
		slog.Warn("OneBot 连接握手失败", "错误", err)
		return
	}
	defer connection.CloseNow()
	server.conn.Store(connection)
	defer server.conn.Store(nil)
	if ctx.Err() != nil {
		return
	}
	server.readyMu.Lock()
	if server.ready != nil {
		close(server.ready)
		server.ready = nil
	}
	server.readyMu.Unlock()
	slog.Info("OneBot 客户端已连接")

	for {
		typ, data, err := connection.Read(r.Context())
		if ctx.Err() != nil {
			return
		}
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
		if err := server.handleMessage(ctx, data); err != nil {
			slog.Warn("处理 OneBot 消息err:", "错误", err)
		}
	}
}

func (server *Server) handleMessage(ctx context.Context, data []byte) error {
	var header struct {
		PostType string `json:"post_type"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return err
	}

	switch header.PostType {
	case "message":
		return server.handleChatMessage(ctx, data)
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

func (server *Server) handleChatMessage(ctx context.Context, data []byte) error {
	var event MessageEvent
	if err := json.Unmarshal(data, &event); err != nil {
		return err
	}
	slog.Debug("收到 OneBot 消息", "类型", event.MessageType)
	space := adapter.Space{Channel: Channel}
	switch event.MessageType {
	case "private":
		space.From, space.ID = "user", string(event.UserID)
	case "group":
		space.From, space.ID = "group", string(event.GroupID)
	default:
		return fmt.Errorf("未知的 OneBot 消息类型 %q", event.MessageType)
	}

	message, err := normalizeMessage(event)
	if err != nil || len(message) == 0 || server.pipeline == nil {
		return err
	}
	if event.UserID == "" || space.ID == "" {
		return fmt.Errorf("OneBot 消息缺少发送者或会话 ID")
	}
	nickname := event.Sender.Nickname
	if nickname == "" {
		nickname = "未知"
	}
	normal := adapter.NormalEvent{
		Adapter:   server,
		MessageID: string(event.MessageID),
		Message:   message,
		Space:     space,
		UserID:    string(event.UserID),
		NickName:  nickname,
	}
	// 下载附件不能阻塞 WebSocket 读循环。
	server.workers.Go(func() {
		cfg := config.Get()
		var members map[string]string
		if cfg != nil {
			members = cfg.OneBot.Members
		}
		prepareImages(ctx, space, message, cfg != nil && cfg.OneBot.IsTarget(space.From, space.ID))
		content, err := modelMessageJSON(normal, event.Time, members)
		if err != nil {
			slog.Error("序列化 OneBot 模型消息失败", "错误", err)
			return
		}
		normal.MessageJSON = content
		server.pipeline.Run(ctx, normal)
	})
	return nil
}

// 只向模型提供发言信息和归一化消息段，保留 OneBot 原始事件中的发送时间。
func modelMessageJSON(event adapter.NormalEvent, timestamp int64, members map[string]string) (string, error) {
	for _, seg := range event.Message {
		if seg.Type == "mention" && seg.Data["name"] == "" {
			id, _ := seg.Data["id"].(string)
			seg.Data["name"] = adapter.ResolveName(id, members, "")
		}
	}
	sentAt := time.Unix(timestamp, 0)
	if timestamp == 0 {
		sentAt = time.Now()
	}
	content := map[string]any{
		"name":    adapter.ResolveName(event.UserID, members, event.NickName),
		"id":      event.UserID,
		"time":    sentAt.Format(time.DateTime),
		"message": event.Message,
	}
	if event.MessageID != "" {
		content["messageId"] = event.MessageID
	}
	data, err := json.Marshal(content)
	return string(data), err
}

func normalizeMessage(event MessageEvent) ([]adapter.MessageSegment, error) {
	if len(event.Message) > 0 && event.Message[0] == '"' {
		var text string
		if err := json.Unmarshal(event.Message, &text); err != nil || text == "" {
			return nil, err
		}
		return []adapter.MessageSegment{{Type: "text", Data: map[string]any{"text": text}}}, nil
	}
	segments, err := event.Segments()
	if err != nil {
		return nil, err
	}
	message := make([]adapter.MessageSegment, 0, len(segments))
	for _, segment := range segments {
		var data map[string]any
		decoder := json.NewDecoder(bytes.NewReader(segment.Data))
		decoder.UseNumber()
		if err := decoder.Decode(&data); err != nil {
			return nil, fmt.Errorf("解析 %s 消息段失败: %w", segment.Type, err)
		}
		if data == nil || segment.Type == "" {
			return nil, fmt.Errorf("OneBot 消息段缺少类型或数据")
		}
		message = append(message, normalizeSegment(segment.Type, data, event.SelfID))
	}
	return message, nil
}

func normalizeSegment(kind string, data map[string]any, selfID ID) adapter.MessageSegment {
	field := func(key string) string {
		switch value := data[key].(type) {
		case string:
			return value
		case json.Number:
			return value.String()
		}
		return ""
	}
	switch kind {
	case "at":
		id, name := field("qq"), field("name")
		isSelf := selfID != "" && id == string(selfID)
		if isSelf {
			name = "我"
		} else if id == "all" && name == "" {
			name = "全体成员"
		}
		kind = "mention"
		data = map[string]any{"id": id, "isSelf": isSelf, "name": name}
	case "reply":
		data["id"] = field("id")
	case "image":
		data = map[string]any{"file": field("file"), "url": field("url"), "alt": field("summary")}
	case "record", "file":
		data["media"] = map[string]any{"uri": field("url")}
		switch kind {
		case "record":
			kind = "voice"
			duration, err := strconv.ParseFloat(field("duration"), 64)
			if err == nil && duration > 0 && !math.IsInf(duration, 1) {
				data["duration"] = duration
			} else {
				delete(data, "duration")
			}
		case "file":
			if field("name") == "" {
				data["name"] = field("file")
			}
		}
	case "share":
		kind = "link_card"
		if content := field("content"); content != "" {
			data["description"] = content
		}
	case "json":
		kind = "link_card"
		var card struct {
			Meta struct {
				Detail struct{ Title string } `json:"detail_1"`
				News   struct{ Title string }
			}
		}
		title := "分享"
		if json.Unmarshal([]byte(field("data")), &card) == nil {
			if card.Meta.Detail.Title != "" {
				title = card.Meta.Detail.Title
			} else if card.Meta.News.Title != "" {
				title = card.Meta.News.Title
			}
		}
		data = map[string]any{"title": title}
	}
	return adapter.MessageSegment{Type: kind, Data: data}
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
