package pipeline

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/config"
	"github.com/chail233/Cith/packages/core-go/internal/memory"
)

type graphAdapter struct {
	adapter.Adapter
	path string
	t    *testing.T
}

func (a *graphAdapter) SendReply(_ adapter.Space, msg []adapter.MessageSegment) error {
	if len(msg) != 1 || msg[0].Type != "file" || msg[0].Data["file"] != nil {
		a.t.Fatal("业务层应只传标准文件段")
	}
	media, _ := msg[0].Data["media"].(map[string]any)
	a.path, _ = media["localPath"].(string)
	if !filepath.IsAbs(a.path) || msg[0].Data["name"] != "memory-graph.html" {
		a.t.Fatal("缺少图谱的本地路径或展示名称")
	}
	if info, err := os.Stat(a.path); err != nil || info.Size() == 0 {
		a.t.Fatal("发送期间图谱应可读", err)
	}
	return nil
}

func TestMemoryGraphFileLifetime(t *testing.T) {
	t.Chdir(t.TempDir())
	cfg := `{"onebot":{"owner":["1"],"targetUserId":[]},"providers":{"local":{"type":"openai-compatible","baseUrl":"http://localhost:8081/v1"}},"models":{"chat":{"provider":"local","model":"test"}}}`
	if err := os.WriteFile("config.json", []byte(cfg), 0600); err != nil || config.LoadConfig("config.json") == nil {
		t.Fatal("加载测试配置失败", err)
	}
	if err := memory.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer memory.Close()
	a := &graphAdapter{t: t}
	ctx := Context{NormalEvent: adapter.NormalEvent{Adapter: a, UserID: "1"}, IsAdmin: true}
	if reply := handleMemoryGraph(t.Context(), &ctx, nil); reply != "" {
		t.Fatal(reply)
	}
	if _, err := os.Stat(a.path); !os.IsNotExist(err) {
		t.Fatal("发送结束后应删除图谱文件", err)
	}
}
