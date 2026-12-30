package session

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"os"
	"path"
	"testing"
	"testing/synctest"
	"time"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/event"
	"github.com/chail233/Cith/packages/core-go/internal/vision"
)

func TestImageCleanup(t *testing.T) {
	t.Chdir(t.TempDir())
	synctest.Test(t, func(t *testing.T) {
		var m Manager
		s := m.GetSession(adapter.Space{ID: "42"}, nil)
		save := func(width int, age time.Duration) string {
			t.Helper()
			var buf bytes.Buffer
			if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, width, 1))); err != nil {
				t.Fatal(err)
			}
			ref, err := vision.Save(s.Space, buf.Bytes())
			if err != nil {
				t.Fatal(err)
			}
			stamp := time.Now().Add(-age)
			if err := os.Chtimes(ref, stamp, stamp); err != nil {
				t.Fatal(err)
			}
			return ref
		}
		const old = 8 * 24 * time.Hour
		expired := save(1, old)
		recent := save(2, 6*24*time.Hour+time.Hour)
		message := save(3, old)
		summary := save(4, old)
		pending := save(5, old)
		folded := save(6, old)
		media := save(7, old)
		call := save(8, old)
		other := path.Join(path.Dir(expired), "other.png")
		if err := os.WriteFile(other, []byte("其他文件"), 0600); err != nil {
			t.Fatal(err)
		}
		stamp := time.Now().Add(-old)
		if err := os.Chtimes(other, stamp, stamp); err != nil {
			t.Fatal(err)
		}
		s.Summary = "历史图片：" + summary
		s.AppendMessage(fantasy.NewUserMessage(`{"media":{"localPath":"`+message+`"}}`),
			fantasy.Message{Role: fantasy.MessageRoleAssistant, Content: []fantasy.MessagePart{fantasy.ToolCallPart{Input: `{"path":"` + call + `"}`}}},
			fantasy.Message{Role: fantasy.MessageRoleTool, Content: []fantasy.MessagePart{
				fantasy.ToolResultPart{Output: fantasy.ToolResultOutputContentText{Text: "图片来源：" + folded}},
				fantasy.ToolResultPart{Output: fantasy.ToolResultOutputContentMedia{MediaType: "image/png", Text: "图片来源：" + media}},
			}})
		s.ReceiveEvent(event.Event{Wake: true, Message: fantasy.NewUserMessage(pending)})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go vision.RunCleanup(ctx, m.ImageReferences)
		synctest.Wait()
		check := func(ref string, exists bool) {
			t.Helper()
			_, err := os.Stat(ref)
			if exists && err != nil || !exists && !os.IsNotExist(err) {
				t.Fatalf("图片 %s 期望存在=%v，实际错误 %v", ref, exists, err)
			}
		}
		check(expired, false)
		check(recent, true)
		for _, ref := range []string{message, summary, pending, folded, media, call, other} {
			check(ref, true)
		}
		s.msgLock.Lock()
		s.Summary = ""
		s.msgLock.Unlock()
		time.Sleep(23 * time.Hour)
		synctest.Wait()
		check(summary, true)
		time.Sleep(time.Hour)
		synctest.Wait()
		check(recent, false)
		check(summary, false)
		check(message, true)
		check(other, true)
	})
}
