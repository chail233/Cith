package onebot

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/media"
)

var attachmentClient = media.NewClient(30 * time.Second)

// incoming 只在一条消息的工作协程内使用。引用和转发沿用外层会话的权限和缓存目录。
type incoming struct {
	server  *Server
	space   adapter.Space
	selfID  ID
	members map[string]string
	allowed bool
	nodes   int
}

func (in *incoming) prepare(ctx context.Context, message []adapter.MessageSegment, depth int) {
	if depth == 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 45*time.Second)
		defer cancel()
	}
	prepareImages(ctx, in.space, message, in.allowed)
	for i, seg := range message {
		switch seg.Type {
		case "voice", "video", "file":
			message[i].Data = in.attachment(ctx, seg)
		case "forward":
			message[i].Data = in.forward(ctx, seg.Data, depth)
		case "reply":
			if depth == 0 && in.allowed {
				in.expandReply(ctx, seg.Data)
			}
		}
	}
}

func (in *incoming) nestedMessage(ctx context.Context, event MessageEvent, depth int) map[string]any {
	event.SelfID = in.selfID
	segments, err := normalizeMessage(event)
	if err != nil || len(segments) == 0 {
		return nil
	}
	in.prepare(ctx, segments, depth+1)
	sender := event.Sender
	if sender.UserID == "" {
		sender.UserID = event.UserID
	}
	return modelMessage(adapter.NormalEvent{
		MessageID: string(event.MessageID), UserID: string(sender.UserID),
		NickName: sender.Nickname, Message: segments,
	}, event.Time, in.members)
}

type fileResult struct {
	Base64 string `json:"base64"`
	File   string `json:"file"`
	URL    string `json:"url"`
	Name   string `json:"file_name"`
}

func (in *incoming) attachment(ctx context.Context, seg adapter.MessageSegment) map[string]any {
	file, _ := seg.Data["file"].(string)
	id, _ := seg.Data["file_id"].(string)
	url, _ := seg.Data["url"].(string)
	name, _ := seg.Data["name"].(string)
	data := make(map[string]any)
	if raw, _ := seg.Data["duration"].(string); raw != "" {
		if n, err := strconv.ParseFloat(raw, 64); err == nil && n > 0 && !math.IsInf(n, 1) {
			data["duration"] = n
		}
	}
	fileIsID := file != "" && !strings.HasPrefix(file, "base64://") && !validHTTPURL(file) && !filepath.IsAbs(file)
	if seg.Type == "file" && name == "" && fileIsID {
		name = file
	}
	if name != "" {
		data["name"] = name
	}
	if !in.allowed {
		return data
	}
	if raw, _ := seg.Data["file_size"].(string); raw != "" {
		if size, err := strconv.ParseInt(raw, 10, 64); err == nil && size > media.MaxAttachmentBytes {
			data["error"] = "附件过大"
			return data
		}
	}

	var result fileResult
	var local bool
	action := "get_file"
	if fileIsID && (id == "" || seg.Type == "voice") {
		id = file
	}
	params := map[string]string{"file_id": id}
	if seg.Type == "voice" {
		action = "get_record"
		params = map[string]string{"file": id, "out_format": "mp3"}
	}
	if id != "" {
		resp, err := in.server.CallAction(ctx, action, params)
		if err == nil && json.Unmarshal(resp.Data, &result) == nil {
			local = resp.localPeer
			if result.Name != "" {
				name = result.Name
				data["name"] = name
			}
		}
	}
	if seg.Type == "voice" {
		name = "voice.mp3"
	} else if seg.Type == "video" && filepath.Ext(name) == "" {
		name = "video.mp4"
	}

	ref, err := in.cacheFile(ctx, result, local, name, url, file)
	if err != nil {
		slog.Warn("缓存 OneBot 附件失败", "类型", seg.Type, "错误", err)
		data["error"] = "附件不可用"
	} else {
		data["media"] = map[string]any{"localPath": ref}
	}
	return data
}

func (in *incoming) cacheFile(ctx context.Context, result fileResult, local bool, name, url, file string) (string, error) {
	save := func(src io.Reader) (string, error) {
		return media.SaveAttachment(in.space, name, src)
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if raw := strings.TrimPrefix(result.Base64, "base64://"); raw != "" {
		return save(base64.NewDecoder(base64.StdEncoding, strings.NewReader(raw)))
	}
	for _, source := range []string{result.File, file} {
		if raw, ok := strings.CutPrefix(source, "base64://"); ok && raw != "" {
			return save(base64.NewDecoder(base64.StdEncoding, strings.NewReader(raw)))
		}
	}
	// 只复制本机协议端通过 RPC 返回的普通文件，不采信聊天段里的本地路径。
	if local && localFileAvailable(result.File) {
		if f, err := os.Open(result.File); err == nil {
			defer f.Close()
			if filepath.Ext(name) == "" {
				name = result.File
			}
			return save(f)
		}
	}
	for _, source := range []string{result.URL, result.File, url, file} {
		if !validHTTPURL(source) {
			continue
		}
		body, err := media.OpenURL(ctx, attachmentClient, source, media.MaxAttachmentBytes)
		if err == nil {
			defer body.Close()
			return save(body)
		}
	}
	return "", errors.New("没有可用的附件来源")
}

func localFileAvailable(path string) bool {
	if !filepath.IsAbs(path) || strings.HasPrefix(filepath.ToSlash(path), "//") {
		return false
	}
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}
