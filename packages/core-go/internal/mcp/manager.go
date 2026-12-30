package mcp

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"

	"github.com/chail233/Cith/packages/core-go/internal/config"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// ServerInfo 只包含可提供给模型的服务信息。
type ServerInfo struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// ToolSchema 是发现工具时返回的定义，Name 可直接用于 CallTool
type ToolSchema struct {
	Name         string `json:"name"`
	Source       string `json:"source"`
	Description  string `json:"description"`
	InputSchema  any    `json:"inputSchema"`
	OutputSchema any    `json:"outputSchema,omitempty"`
}

type toolRoute struct {
	server string
	name   string
}

var GlobalMCPManager = NewMCPManager(NewClient())

type MCPManager struct {
	client     *Client
	refreshing chan struct{}
	mu         sync.RWMutex
	routes     map[string]toolRoute
}

// NewMCPManager 接管客户端，所有会话共享同一组 MCP 连接。
func NewMCPManager(client *Client) *MCPManager {
	return &MCPManager{client: client, refreshing: make(chan struct{}, 1)}
}

// ListServers 按配置顺序列出已启用的服务，不建立连接或查询工具。
func (m *MCPManager) ListServers() []ServerInfo {
	cfg := config.Get()
	if cfg == nil {
		return nil
	}
	servers := make([]ServerInfo, 0, len(cfg.MCPServers))
	seen := make(map[string]bool)
	for _, server := range cfg.MCPServers {
		name := strings.TrimSpace(server.Name)
		if server.Disabled || name == "" || seen[name] {
			continue
		}
		seen[name] = true
		servers = append(servers, ServerInfo{Name: name, Description: strings.TrimSpace(server.Description)})
	}
	return servers
}

func (m *MCPManager) ListTools(ctx context.Context) ([]ToolSchema, error) {
	return m.SearchTools(ctx, "")
}

// SearchTools 按名称做大小写无关的子串匹配。每次发现都刷新完整路由，关键词只过滤返回值
func (m *MCPManager) SearchTools(ctx context.Context, keyword string) ([]ToolSchema, error) {
	if m.client == nil {
		return nil, errors.New("MCP 工具管理器未绑定客户端")
	}
	// 保证并发发现时旧结果不会覆盖新路由，工具调用无需等待网络查询。
	select {
	case m.refreshing <- struct{}{}:
		defer func() { <-m.refreshing }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	tools, err := m.client.ListTools(ctx)
	if err != nil {
		return nil, err
	}
	keyword = strings.ToLower(strings.TrimSpace(keyword))
	routes := make(map[string]toolRoute, len(tools))
	result := make([]ToolSchema, 0, len(tools))
	for _, tool := range tools {
		name := toolName(tool.ServerName, tool.Name)
		if _, exists := routes[name]; exists {
			return nil, fmt.Errorf("MCP 工具名称冲突 %q", name)
		}
		routes[name] = toolRoute{server: tool.ServerName, name: tool.Name}
		// 原名仍可检索，避免中文或被截断的部分无法命中。
		if !strings.Contains(strings.ToLower(name), keyword) &&
			!strings.Contains(strings.ToLower(tool.ServerName), keyword) &&
			!strings.Contains(strings.ToLower(tool.Name), keyword) {
			continue
		}
		result = append(result, ToolSchema{
			Name: name, Source: tool.ServerName, Description: tool.Description,
			InputSchema: tool.InputSchema, OutputSchema: tool.OutputSchema,
		})
	}
	m.mu.Lock()
	m.routes = routes
	m.mu.Unlock()
	return result, nil
}

// CallTool 精确匹配对外名称，保留 MCP 原始内容、结构化数据和 IsError
func (m *MCPManager) CallTool(ctx context.Context, name string, args map[string]any) (*sdk.CallToolResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.RLock()
	route, ok := m.routes[name]
	m.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("未发现 MCP 工具 %q，请先查询工具列表", name)
	}
	return m.client.CallTool(ctx, route.server, route.name, args)
}

// Close 与工具发现串行，避免关闭后又写回旧路由。
func (m *MCPManager) Close() error {
	if m.client == nil {
		return nil
	}
	m.refreshing <- struct{}{}
	defer func() { <-m.refreshing }()
	m.mu.Lock()
	m.routes = nil
	m.mu.Unlock()
	return m.client.Close()
}

var invalidNameChar = regexp.MustCompile(`[^a-zA-Z0-9_-]`)

// toolName 保持常规名称可读。清洗、截断或服务名含分隔符时，用原始名称对生成稳定后缀。
func toolName(server, tool string) string {
	const prefix = "mcp_"
	const maxLen = 64
	s := invalidNameChar.ReplaceAllString(server, "_")
	t := invalidNameChar.ReplaceAllString(tool, "_")
	name := prefix + s + "_" + t
	if len(name) <= maxLen && s == server && t == tool && !strings.Contains(s, "_") {
		return name
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%q/%q", server, tool)))
	suffix := fmt.Sprintf("_%x", sum[:6])
	room := maxLen - len(prefix) - 1 - len(suffix)
	// 优先保留工具名，同时为超长服务名留出可检索的前缀。
	t = t[:min(len(t), room-min(len(s), 16))]
	s = s[:min(len(s), room-len(t))]
	return prefix + s + "_" + t + suffix
}
