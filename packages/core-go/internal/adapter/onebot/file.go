package onebot

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
)

// 在写入 WebSocket 前转换整条消息，不修改业务层的原始消息段。
func replySegments(message []adapter.MessageSegment, group bool) ([]adapter.MessageSegment, error) {
	out := slices.Clone(message)
	for i, seg := range message {
		switch seg.Type {
		case "reply":
			id, _ := seg.Data["id"].(string)
			if i != 0 || strings.TrimSpace(id) == "" || !slices.ContainsFunc(message[1:], hasReplyContent) {
				return nil, fmt.Errorf("引用段必须位于消息开头，包含消息 ID 并附带回复内容")
			}
			out[i].Data = map[string]any{"id": id}
		case "mention":
			id, _ := seg.Data["id"].(string)
			if !group {
				return nil, fmt.Errorf("只能在群聊中 @ 成员")
			}
			if n, err := strconv.ParseUint(id, 10, 64); id != "all" && (err != nil || n == 0) {
				return nil, fmt.Errorf("请指定有效的成员 ID 或 all")
			}
			out[i] = adapter.MessageSegment{Type: "at", Data: map[string]any{"qq": id}}
		case "link_card":
			card, err := linkCard(seg.Data)
			if err != nil {
				return nil, err
			}
			out[i] = card
		case "image", "video", "voice":
			media, _ := seg.Data["media"].(map[string]any)
			file, err := mediaFile(media)
			if err != nil {
				return nil, err
			}
			if seg.Type == "voice" {
				out[i].Type = "record"
			}
			out[i].Data = map[string]any{"file": file}
		case "file":
			media, _ := seg.Data["media"].(map[string]any)
			path, ok := media["localPath"].(string)
			if !ok {
				continue
			}
			file, err := localFile(path)
			if err != nil {
				return nil, err
			}
			name, _ := seg.Data["name"].(string)
			if name == "" {
				name = filepath.Base(path)
			}
			out[i].Data = map[string]any{"file": file, "name": name}
		}
	}
	return out, nil
}

func hasReplyContent(seg adapter.MessageSegment) bool {
	switch seg.Type {
	case "text":
		text, _ := seg.Data["text"].(string)
		return strings.TrimSpace(text) != ""
	case "image", "video", "file":
		return true
	default:
		return false
	}
}

func mediaFile(media map[string]any) (string, error) {
	path, _ := media["localPath"].(string)
	uri, _ := media["uri"].(string)
	if (path == "") == (uri == "") {
		return "", fmt.Errorf("媒体必须指定 localPath 或 uri 其中一项")
	}
	if path != "" {
		return localFile(path)
	}
	if !validHTTPURL(uri) {
		return "", fmt.Errorf("媒体链接必须是有效的 HTTP 或 HTTPS 地址")
	}
	return uri, nil
}

func validHTTPURL(uri string) bool {
	u, err := url.Parse(uri)
	return err == nil && u.Hostname() != "" && (u.Scheme == "http" || u.Scheme == "https")
}

func localFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("读取待发送文件失败: %w", err)
	}
	return "base64://" + base64.StdEncoding.EncodeToString(data), nil
}
