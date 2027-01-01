package onebot

import (
	"context"
	"encoding/base64"
	"log/slog"
	"strings"
	"time"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/vision"
)

// 只保留描述和本地引用，避免把下载凭证或图片正文写入对话。
func prepareImages(parent context.Context, space adapter.Space, message []adapter.MessageSegment, allowed bool) {
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	defer cancel()
	for i, seg := range message {
		if seg.Type != "image" {
			continue
		}
		data := map[string]any{}
		if alt, _ := seg.Data["alt"].(string); alt != "" {
			data["alt"] = alt
		}
		message[i].Data = data
		if !allowed {
			continue
		}
		url, _ := seg.Data["url"].(string)
		file, _ := seg.Data["file"].(string)
		var path string
		var err error
		if raw, ok := strings.CutPrefix(file, "base64://"); ok {
			var buf []byte
			buf, err = base64.StdEncoding.DecodeString(raw)
			if err == nil {
				path, err = vision.Save(space, buf)
			}
		} else {
			if url == "" {
				url = file
			}
			path, err = vision.Download(ctx, space, url)
		}
		if err != nil {
			slog.Warn("保存 OneBot 图片失败", "错误", err)
			data["error"] = "图片不可用"
			continue
		}
		data["media"] = map[string]any{"localPath": path}
	}
}
