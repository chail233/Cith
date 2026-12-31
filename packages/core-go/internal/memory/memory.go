package memory

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/chail233/Cith/packages/core-go/internal/config"
	"github.com/chail233/Cith/packages/core-go/internal/model"
	"github.com/chail233/gomory"
)

const dataDir = config.RootDir + "/gomory"

var ErrNotReady = errors.New("长期记忆未启用或尚未启动")

var store struct {
	sync.RWMutex
	db *gomory.Gomory
}

// Start 使用当前配置启动一次，禁用长期记忆时不创建数据库。
func Start(ctx context.Context) error {
	store.Lock()
	defer store.Unlock()
	if store.db != nil {
		return nil
	}
	cfg := config.Get()
	if cfg == nil {
		return errors.New("尚未加载长期记忆配置")
	}
	if !cfg.EnableLongTermMemory {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	lm, err := model.New(ctx, cfg.GomoryModelRole())
	if err != nil {
		return fmt.Errorf("创建长期记忆模型失败: %w", err)
	}
	db := gomory.New()
	if err := db.StartWithModelAndConfig(ctx, dataDir, completer{model: lm}, cfg.Gomory); err != nil {
		return fmt.Errorf("启动长期记忆失败: %w", err)
	}
	store.db = db
	return nil
}

func Ready() bool {
	store.RLock()
	defer store.RUnlock()
	return store.db != nil
}

func ExportHTML(ctx context.Context, path string) error {
	store.RLock()
	defer store.RUnlock()
	if store.db == nil {
		return ErrNotReady
	}
	return gomory.ExportHTML(ctx, dataDir, path)
}

// Close 等待进行中的读写结束，再停止自动遗忘并关闭数据库。
func Close() error {
	store.Lock()
	defer store.Unlock()
	if store.db == nil {
		return nil
	}
	err := store.db.Close()
	store.db = nil
	return err
}

type sessionKey struct{}

// Push 写入一段对话。sessionID 只用于归属模型用量，记忆库由各会话共享。
func Push(ctx context.Context, sessionID, history string) error {
	if strings.TrimSpace(history) == "" {
		return errors.New("长期记忆写入内容不能为空")
	}
	store.RLock()
	defer store.RUnlock()
	if store.db == nil {
		return ErrNotReady
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return store.db.Push(context.WithValue(ctx, sessionKey{}, sessionID), history)
}
