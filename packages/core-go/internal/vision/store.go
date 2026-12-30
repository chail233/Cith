package vision

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path"
	"regexp"
	"syscall"
	"time"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/config"
)

var imageClient = &http.Client{
	Timeout: 12 * time.Second,
	Transport: &http.Transport{DialContext: (&net.Dialer{Control: func(_, address string, _ syscall.RawConn) error {
		addr, err := netip.ParseAddrPort(address)
		ip := addr.Addr().Unmap()
		if err != nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || netip.MustParsePrefix("100.64.0.0/10").Contains(ip) {
			return errors.New("仅允许公网图片地址")
		}
		return nil
	}}).DialContext},
}

func Download(ctx context.Context, space adapter.Space, url string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil || req.URL.Hostname() == "" || req.URL.User != nil || (req.URL.Scheme != "http" && req.URL.Scheme != "https") {
		return "", errors.New("图片地址无效")
	}
	res, err := imageClient.Do(req)
	if err != nil {
		return "", errors.New("请求图片失败")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.ContentLength > maxBytes {
		return "", errors.New("下载图片失败或文件过大")
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxBytes+1))
	if err != nil {
		return "", err
	}
	return Save(space, data)
}

func directory(space adapter.Space) string {
	key, _ := json.Marshal(space)
	return fmt.Sprintf("%s/%x", config.ImagesDir, sha256.Sum256(key))
}

// Save 用内容摘要去重，路径不采用消息中提供的文件名。
func Save(space adapter.Space, data []byte) (string, error) {
	_, format, err := inspect(data)
	if err != nil {
		return "", err
	}
	dir := directory(space)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	name := fmt.Sprintf("%x.%s", sha256.Sum256(data), format)
	file, err := os.CreateTemp(dir, ".image-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(data)
	if err = errors.Join(err, file.Close()); err != nil {
		return "", err
	}
	target := path.Join(dir, name)
	cacheMu.Lock()
	defer cacheMu.Unlock()
	if err = os.Rename(file.Name(), target); err != nil {
		return "", err
	}
	return target, nil
}

var imageName = regexp.MustCompile(`^[0-9a-f]{64}\.(png|jpeg|gif|webp)$`)

// Read 只接受当前会话的缓存引用，禁止通过工具访问任意路径。
func Read(space adapter.Space, ref string) ([]byte, error) {
	dir := directory(space)
	if !imageName.MatchString(path.Base(ref)) || ref != path.Join(dir, path.Base(ref)) {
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
