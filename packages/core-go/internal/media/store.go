package media

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"strings"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/config"
)

const MaxAttachmentBytes = 64 << 20

const (
	imagePattern      = `[0-9a-f]{64}\.(png|jpeg|gif|webp)`
	attachmentPattern = `[0-9a-f]{64}\.[a-z0-9]{1,12}`
)

var (
	imageName      = regexp.MustCompile("^" + imagePattern + "$")
	attachmentName = regexp.MustCompile("^" + attachmentPattern + "$")
	extension      = regexp.MustCompile(`^\.[a-z0-9]{1,12}$`)
	reference      = regexp.MustCompile(regexp.QuoteMeta(config.ImagesDir) + `/[0-9a-f]{64}/` + imagePattern + "|" + regexp.QuoteMeta(config.AttachmentsDir) + `/[0-9a-f]{64}/` + attachmentPattern)
)

func References(text string) []string {
	return reference.FindAllString(text, -1)
}

func directory(base string, space adapter.Space) string {
	key, _ := json.Marshal(space)
	return fmt.Sprintf("%s/%x", base, sha256.Sum256(key))
}

func ImageDirectory(space adapter.Space) string {
	return directory(config.ImagesDir, space)
}

func ValidImageName(name string) bool {
	return imageName.MatchString(name)
}

// SaveAttachment 只保留安全的扩展名，原始文件名不参与路径拼接。
func SaveAttachment(space adapter.Space, name string, src io.Reader) (string, error) {
	ext := strings.ToLower(path.Ext(name))
	if !extension.MatchString(ext) {
		ext = ".bin"
	}
	return Save(directory(config.AttachmentsDir, space), ext, src, MaxAttachmentBytes)
}

// Save 边写入边计算内容摘要，读取完成且未超限才替换缓存。
func Save(dir, ext string, src io.Reader, limit int64) (string, error) {
	if !extension.MatchString(ext) {
		return "", errors.New("无效的媒体扩展名")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	file, err := os.CreateTemp(dir, ".media-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(file.Name())
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(file, hash), io.LimitReader(src, limit+1))
	if err = errors.Join(err, file.Close()); err != nil {
		return "", err
	}
	if n > limit {
		return "", errors.New("媒体文件过大")
	}
	target := path.Join(dir, fmt.Sprintf("%x%s", hash.Sum(nil), ext))
	cacheMu.Lock()
	defer cacheMu.Unlock()
	if err = os.Rename(file.Name(), target); err != nil {
		return "", err
	}
	return target, nil
}
