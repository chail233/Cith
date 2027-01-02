package media

import (
	"os"
	"path"
	"strings"
	"testing"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/config"
)

func TestAttachmentStore(t *testing.T) {
	t.Chdir(t.TempDir())
	save := func(id, name string) string {
		t.Helper()
		ref, err := SaveAttachment(adapter.Space{Channel: "onebot", From: "group", ID: id}, name, strings.NewReader("content"))
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	first := save("1", "../../example.PDF")
	if first != save("1", "other.pdf") || first == save("2", "other.pdf") || path.Dir(path.Dir(first)) != config.AttachmentsDir || path.Ext(first) != ".pdf" {
		t.Fatalf("缓存未正确去重、隔离会话或处理路径: %s", first)
	}
	if ref := save("1", "example.bad ext"); path.Ext(ref) != ".bin" {
		t.Fatalf("非法扩展名未替换: %s", ref)
	}
	dir := t.TempDir()
	if _, err := Save(dir, ".bin", strings.NewReader("too big"), 3); err == nil {
		t.Fatal("超限文件不应写入缓存")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("写入失败后有残留文件: %v %v", entries, err)
	}
}
