package vision

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"regexp"
	"sync"
	"time"

	"github.com/chail233/Cith/packages/core-go/internal/config"
)

const imageRetention = 7 * 24 * time.Hour

var (
	cacheMu        sync.Mutex
	sessionDirName = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// RunCleanup 启动时清理一次，之后每 24 小时重新获取仍在引用的图片。
func RunCleanup(ctx context.Context, references func() map[string]struct{}) {
	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	for ctx.Err() == nil {
		cleanupImages(time.Now().Add(-imageRetention), references())
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func cleanupImages(cutoff time.Time, refs map[string]struct{}) {
	root, err := os.OpenRoot(config.RootDir)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			slog.Warn("打开图片缓存目录失败", "错误", err)
		}
		return
	}
	defer root.Close()
	dir := path.Base(config.ImagesDir)
	// WalkDir 不跟随符号链接，仅进入按会话哈希命名的一级目录。
	err = fs.WalkDir(root.FS(), dir, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				slog.Warn("扫描图片缓存失败", "错误", err)
			}
			return nil
		}
		if name == dir {
			return nil
		}
		if entry.IsDir() {
			if path.Dir(name) != dir || !sessionDirName.MatchString(entry.Name()) {
				return fs.SkipDir
			}
			return nil
		}
		if path.Dir(name) == dir || !entry.Type().IsRegular() || !imageName.MatchString(entry.Name()) {
			return nil
		}
		if _, ok := refs[path.Join(config.RootDir, name)]; ok {
			return nil
		}
		if err := removeExpired(root, name, cutoff); err != nil && !errors.Is(err, fs.ErrNotExist) {
			slog.Warn("清理过期图片失败", "错误", err)
		}
		return nil
	})
	if err != nil {
		slog.Warn("清理图片缓存失败", "错误", err)
	}
}

// 与 Save 替换同名文件互斥，避免误删刚刚再次收到的图片。
func removeExpired(root *os.Root, name string, cutoff time.Time) error {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	info, err := root.Lstat(name)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || !info.ModTime().Before(cutoff) {
		return nil
	}
	return root.Remove(name)
}
