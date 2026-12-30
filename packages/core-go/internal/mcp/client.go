package mcp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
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
	mu       sync.RWMutex
	sessions map[string]*sdk.ClientSession
	tools    []Tool
}

func Connect(ctx context.Context) (*Client, error) {
	cfg := config.Get()
	if cfg == nil {
		return nil, errors.New("尚未加载配置")
	}
	c := &Client{sessions: make(map[string]*sdk.ClientSession)}
	var failures []error
	for _, server := range cfg.MCPServers {
		if err := ctx.Err(); err != nil {
			return nil, errors.Join(err, c.Close())
		}
		if server.Disabled {
			continue
		}
		server.Name = strings.TrimSpace(server.Name)
		if _, ok := c.sessions[server.Name]; ok {
			slog.Warn("跳过重名 MCP 服务", "服务", server.Name)
			continue
		}
		if err := c.connectServer(ctx, server); err != nil {
			// 底层错误可能包含带凭证的请求地址，日志只记录服务名。
			if ctx.Err() == nil {
				slog.Warn("跳过不可用的 MCP 服务", "服务", server.Name)
			}
			failures = append(failures, fmt.Errorf("MCP 服务 %q: %w", server.Name, err))
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, errors.Join(err, c.Close())
	}
	if len(c.sessions) == 0 && len(failures) > 0 {
		return nil, errors.Join(failures...)
	}
	return c, nil
}

func (c *Client) connectServer(ctx context.Context, server config.MCPServerConfig) error {
	if server.Name == "" {
		return errors.New("缺少服务名称")
	}
	transport, err := newTransport(server)
	if err != nil {
		return err
	}
	// 超时仅覆盖握手和工具发现，后续调用使用各自的上下文。
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	client := sdk.NewClient(&sdk.Implementation{Name: "Cith", Version: "1"}, nil)
	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		return err
	}
	var tools []Tool
	if caps := session.InitializeResult().Capabilities; caps != nil && caps.Tools != nil {
		for tool, err := range session.Tools(ctx, nil) {
			if err != nil {
				return errors.Join(fmt.Errorf("获取工具列表失败: %w", err), session.Close())
			}
			tools = append(tools, Tool{ServerName: server.Name, Tool: *tool})
		}
	}
	c.sessions[server.Name] = session
	c.tools = append(c.tools, tools...)
	return nil
}

func (c *Client) ListTools() []Tool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return slices.Clone(c.tools)
}

func (c *Client) CallTool(ctx context.Context, server, name string, args map[string]any) (*sdk.CallToolResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.RLock()
	session := c.sessions[server]
	c.mu.RUnlock()
	if session == nil {
		return nil, fmt.Errorf("MCP 服务 %q 未连接", server)
	}
	if args == nil {
		args = map[string]any{}
	}
	return session.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: args})
}

func (c *Client) Close() error {
	c.mu.Lock()
	sessions := c.sessions
	c.sessions, c.tools = nil, nil
	c.mu.Unlock()

	var errs []error
	for name, session := range sessions {
		if err := session.Close(); err != nil {
			errs = append(errs, fmt.Errorf("关闭 MCP 服务 %q 失败: %w", name, err))
		}
	}
	return errors.Join(errs...)
}
