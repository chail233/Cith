package mcp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/chail233/Cith/packages/core-go/internal/config"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type Tool struct {
	ServerName string `json:"serverName"`
	sdk.Tool
}

type Client struct {
	refreshing chan struct{}
	mu         sync.Mutex
	sessions   map[string]*connection
}

type connection struct {
	server  config.MCPServerConfig
	session *sdk.ClientSession
	active  int // 受 Client.mu 保护，退役连接等最后一次调用完成后关闭。
}

// Connect 只建立连接，首次列举工具时再查询各个服务
func Connect(ctx context.Context) (*Client, error) {
	c := &Client{refreshing: make(chan struct{}, 1), sessions: make(map[string]*connection)}
	if _, err := c.refresh(ctx, false); err != nil {
		return nil, err
	}
	return c, nil
}

// ListTools 按当前内存配置同步连接，并按配置顺序合并各服务的工具列表
func (c *Client) ListTools(ctx context.Context) ([]Tool, error) {
	return c.refresh(ctx, true)
}

func (c *Client) refresh(ctx context.Context, list bool) ([]Tool, error) {
	if c.refreshing == nil {
		return nil, errors.New("MCP 客户端未初始化")
	}
	// 串行更新连接表。等待中的查询可以取消，网络请求不占用调用锁。
	select {
	case c.refreshing <- struct{}{}:
		defer func() { <-c.refreshing }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if c.sessions == nil {
		return nil, errors.New("MCP 客户端已关闭")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cfg := config.Get()
	if cfg == nil {
		return nil, errors.New("尚未加载配置")
	}
	type result struct {
		name  string
		conn  *connection
		tools []Tool
		err   error
	}
	results := make([]result, len(cfg.MCPServers))
	seen := make(map[string]bool)
	var wg sync.WaitGroup
	for i, server := range cfg.MCPServers {
		if server.Disabled {
			continue
		}
		server.Name = strings.TrimSpace(server.Name)
		if seen[server.Name] {
			slog.Warn("跳过重名 MCP 服务", "服务", server.Name)
			continue
		}
		seen[server.Name] = true
		r := &results[i]
		r.name = server.Name
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			r.conn = c.sessions[server.Name]
			if r.conn == nil || !reflect.DeepEqual(r.conn.server, server) {
				r.conn, r.err = connectServer(ctx, server)
			}
			if list && r.err == nil {
				r.tools, r.err = r.conn.listTools(ctx)
			}
		})
	}
	wg.Wait()

	// 取消时保留原连接表，只关闭本轮新建的连接。
	cancelErr := ctx.Err()
	next := make(map[string]*connection)
	var tools []Tool
	var failures []error
	for _, r := range results {
		if cancelErr != nil || r.err != nil {
			if r.conn != nil && r.conn != c.sessions[r.name] {
				r.conn.session.Close()
			}
			if cancelErr == nil {
				slog.Warn("跳过不可用的 MCP 服务", "服务", r.name)
				failures = append(failures, fmt.Errorf("MCP 服务 %q: %w", r.name, r.err))
			}
			continue
		}
		if r.conn != nil {
			next[r.name] = r.conn
			tools = append(tools, r.tools...)
		}
	}
	if cancelErr != nil {
		return nil, cancelErr
	}
	if err := c.replace(next); err != nil {
		slog.Warn("关闭旧 MCP 连接失败", "错误", err)
	}
	if len(next) == 0 && len(failures) > 0 {
		return nil, errors.Join(failures...)
	}
	return tools, nil
}

func connectServer(ctx context.Context, server config.MCPServerConfig) (*connection, error) {
	if server.Name == "" {
		return nil, errors.New("缺少服务名称")
	}
	transport, err := newTransport(server)
	if err != nil {
		return nil, err
	}
	client := sdk.NewClient(&sdk.Implementation{Name: "Cith", Version: "1"}, &sdk.ClientOptions{
		// 注册回调让 SDK 订阅变更并使其 TTL 缓存失效，实际查询留到下次 ListTools。
		ToolListChangedHandler: func(context.Context, *sdk.ToolListChangedRequest) {},
	})
	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		return nil, err
	}
	return &connection{server: server, session: session}, nil
}

func (conn *connection) listTools(ctx context.Context) ([]Tool, error) {
	var tools []Tool
	if caps := conn.session.InitializeResult().Capabilities; caps != nil && caps.Tools != nil {
		for tool, err := range conn.session.Tools(ctx, nil) {
			if err != nil {
				return nil, fmt.Errorf("获取工具列表失败: %w", err)
			}
			tools = append(tools, Tool{ServerName: conn.server.Name, Tool: *tool})
		}
	}
	return tools, nil
}

func (c *Client) CallTool(ctx context.Context, server, name string, args map[string]any) (*sdk.CallToolResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	conn := c.sessions[server]
	if conn == nil {
		c.mu.Unlock()
		return nil, fmt.Errorf("MCP 服务 %q 未连接", server)
	}
	conn.active++
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		conn.active--
		closeOld := conn.active == 0 && c.sessions[server] != conn
		c.mu.Unlock()
		if closeOld {
			conn.session.Close()
		}
	}()
	if args == nil {
		args = map[string]any{}
	}
	return conn.session.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: args})
}

func (c *Client) Close() error {
	if c.refreshing == nil {
		return nil
	}
	c.refreshing <- struct{}{}
	defer func() { <-c.refreshing }()
	return c.replace(nil)
}

func (c *Client) replace(next map[string]*connection) error {
	c.mu.Lock()
	old := c.sessions
	c.sessions = next
	for name, conn := range old {
		if conn == next[name] || conn.active > 0 {
			delete(old, name)
		}
	}
	c.mu.Unlock()

	var errs []error
	for name, conn := range old {
		if err := conn.session.Close(); err != nil {
			errs = append(errs, fmt.Errorf("关闭 MCP 服务 %q 失败: %w", name, err))
		}
	}
	return errors.Join(errs...)
}
