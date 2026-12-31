package onebot

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
)

// 在写入 WebSocket 前转换本地文件，不修改业务层的原始消息段。
func replySegments(message []adapter.MessageSegment) ([]adapter.MessageSegment, error) {
	out := slices.Clone(message)
	for i, seg := range message {
		if seg.Type != "file" {
			continue
		}
		media, _ := seg.Data["media"].(map[string]any)
		path, ok := media["localPath"].(string)
		if !ok {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("读取待发送文件失败: %w", err)
		}
		name, _ := seg.Data["name"].(string)
		if name == "" {
			name = filepath.Base(path)
		}
		out[i].Data = map[string]any{
			"file": "base64://" + base64.StdEncoding.EncodeToString(data),
			"name": name,
		}
	}
	return out, nil
}
