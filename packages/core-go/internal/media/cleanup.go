package media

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

const retention = 7 * 24 * time.Hour

var (
	cacheMu        sync.Mutex
	sessionDirName = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// RunCleanup 启动时清理一次，之后每 24 小时重新获取仍在引用的媒体。
func RunCleanup(ctx context.Context, references func() map[string]struct{}) {
	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	for ctx.Err() == nil {
		cutoff, refs := time.Now().Add(-retention), references()
		cleanupDir(config.ImagesDir, imageName, cutoff, refs)
		cleanupDir(config.AttachmentsDir, attachmentName, cutoff, refs)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func cleanupDir(base string, pattern *regexp.Regexp, cutoff time.Time, refs map[string]struct{}) {
	root, err := os.OpenRoot(config.RootDir)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			slog.Warn("打开媒体缓存目录失败", "错误", err)
		}
		return
	}
	defer root.Close()
	dir := path.Base(base)
	// WalkDir 不跟随符号链接，仅进入按会话哈希命名的一级目录。
	err = fs.WalkDir(root.FS(), dir, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				slog.Warn("扫描媒体缓存失败", "错误", err)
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
		if path.Dir(name) == dir || !entry.Type().IsRegular() || !pattern.MatchString(entry.Name()) {
			return nil
		}
		if _, ok := refs[path.Join(config.RootDir, name)]; ok {
			return nil
		}
		if err := removeExpired(root, name, cutoff); err != nil && !errors.Is(err, fs.ErrNotExist) {
			slog.Warn("清理过期媒体失败", "错误", err)
		}
		return nil
	})
	if err != nil {
		slog.Warn("清理媒体缓存失败", "错误", err)
	}
}

// 与保存时替换同名文件互斥，避免误删刚刚再次收到的媒体。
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
