package mcp

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os/exec"
	"strings"

	"github.com/chail233/Cith/packages/core-go/internal/config"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func newTransport(server config.MCPServerConfig) (sdk.Transport, error) {
	switch server.Transport {
	case "", "stdio":
		command := strings.TrimSpace(server.Command)
		if command == "" {
			return nil, errors.New("stdio 缺少 command")
		}
		if command == "$NODE" {
			command = "node"
		}
		// 进程生命周期由 CommandTransport 管理，握手结束后仍需保持运行。
		cmd := exec.Command(command, server.Args...)
		cmd.Env = cmd.Environ()
		for key, value := range server.Env {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
		return &sdk.CommandTransport{Command: cmd}, nil

	case "http", "streamable-http", "sse", "old_sse":
		endpoint, err := url.Parse(server.URL)
		if err != nil || endpoint.Hostname() == "" || (endpoint.Scheme != "http" && endpoint.Scheme != "https") {
			return nil, errors.New("MCP 服务需要有效的 HTTP 或 HTTPS 地址")
		}
		client := &http.Client{Transport: &headerTransport{endpoint, maps.Clone(server.Headers)}}
		// 沿用原配置约定，sse 指 Streamable HTTP，old_sse 才是旧版 SSE。
		if server.Transport == "old_sse" {
			return &sdk.SSEClientTransport{Endpoint: server.URL, HTTPClient: client}, nil
		}
		return &sdk.StreamableClientTransport{Endpoint: server.URL, HTTPClient: client}, nil
	default:
		return nil, fmt.Errorf("不支持的 MCP 传输类型 %q", server.Transport)
	}
}

type headerTransport struct {
	endpoint *url.URL
	headers  map[string]string
}

func (t *headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	// 旧版 SSE 由服务端指定消息地址，避免把认证头发往其他来源。
	if req.URL.Scheme != t.endpoint.Scheme || !strings.EqualFold(req.URL.Host, t.endpoint.Host) {
		if req.Body != nil {
			req.Body.Close()
		}
		return nil, errors.New("拒绝跨源 MCP 请求")
	}
	req = req.Clone(req.Context())
	for key, value := range t.headers {
		req.Header.Set(key, value)
	}
	return http.DefaultTransport.RoundTrip(req)
}
