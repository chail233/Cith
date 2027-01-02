package vision

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"time"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/media"
)

var imageClient = media.NewClient(12 * time.Second)

func Download(ctx context.Context, space adapter.Space, url string) (string, error) {
	body, err := media.OpenURL(ctx, imageClient, url, maxBytes)
	if err != nil {
		return "", err
	}
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, maxBytes+1))
	if err != nil {
		return "", err
	}
	return Save(space, data)
}

func Save(space adapter.Space, data []byte) (string, error) {
	_, format, err := inspect(data)
	if err != nil {
		return "", err
	}
	return media.Save(media.ImageDirectory(space), "."+format, bytes.NewReader(data), maxBytes)
}

// Read 只接受当前会话的缓存引用，禁止通过工具访问任意路径。
func Read(space adapter.Space, ref string) ([]byte, error) {
	dir := media.ImageDirectory(space)
	if !media.ValidImageName(path.Base(ref)) || ref != path.Join(dir, path.Base(ref)) {
		return nil, errors.New("无效的会话图片引用")
	}
	file, err := os.OpenInRoot(dir, path.Base(ref))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxBytes || path.Base(ref) != fmt.Sprintf("%x%s", sha256.Sum256(data), path.Ext(ref)) {
		return nil, errors.New("图片校验失败")
	}
	return data, nil
}
