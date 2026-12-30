package usage

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/chail233/Cith/packages/core-go/internal/config"
)

const Dir = config.RootDir + "/usage"

var writeMu sync.Mutex

func RecordUsage(record Record) error {
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	if err := os.MkdirAll(Dir, 0700); err != nil {
		return err
	}
	path := filepath.Join(Dir, record.Time.Format(time.DateOnly)+".json")
	history, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		history = []byte("[]")
	} else if err != nil {
		return err
	}
	history = bytes.TrimSpace(history)
	if !json.Valid(history) || history[0] != '[' {
		return errors.New("用量文件不是有效的 JSON 数组，已保留原文件：" + path)
	}

	// 保留已有记录的原始字段，无需逐条反序列化和重新编码。
	history = bytes.TrimSpace(history[:len(history)-1])
	if len(history) > 1 {
		history = append(history, ',')
	}
	history = append(history, '\n')
	history = append(history, data...)
	history = append(history, '\n', ']', '\n')
	tmp, err := os.CreateTemp(Dir, ".usage-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(history)
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
