package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/scheduler"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// 从 OneBot 消息发起一次性任务，等到期后由 Core 主动向原群发言。
func TestScheduledWake(t *testing.T) {
	t.Run("工具创建", func(t *testing.T) { testScheduledWake(t, false) })
	t.Run("重启补执行", func(t *testing.T) { testScheduledWake(t, true) })
}

func testScheduledWake(t *testing.T, restore bool) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Stream     bool
			ToolChoice json.RawMessage `json:"tool_choice"`
			Tools      []struct {
				Function struct {
					Name       string
					Parameters json.RawMessage
				}
			}
			Messages []struct {
				Role    string
				Content json.RawMessage
				CallID  string `json:"tool_call_id"`
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
			t.Error("模型请求无效", err)
			return
		}
		if !req.Stream {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"无"},"finish_reason":"stop"}]}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		last := req.Messages[len(req.Messages)-1]
		var content string
		if err := json.Unmarshal(last.Content, &content); err != nil {
			t.Error(err)
			return
		}
		switch {
		case last.Role == "user" && strings.Contains(content, "设个闹钟"):
			for _, tool := range req.Tools {
				if tool.Function.Name == "schedule" && bytes.Contains(tool.Function.Parameters, []byte(`"everyMinutes"`)) {
					writeToolCall(w, "ack", "send_message", `{"segments":[]}`)
					return
				}
			}
			t.Error("模型缺少 schedule 工具或时间规则")
			writeToolCall(w, "end", "finish_turn", "{}")
		case last.CallID == "ack":
			at := time.Now().Add(3 * time.Second).Format(time.DateTime)
			writeToolCall(w, "create", "schedule", fmt.Sprintf(`{"action":"create","prompt":"提醒喝水","schedule":{"kind":"once","at":%q}}`, at))
		case last.CallID == "create":
			var job scheduler.Job
			if err := json.Unmarshal([]byte(content), &job); err != nil || job.CreatorID != "42" || job.Space.ID != "123" || !job.Enabled {
				t.Errorf("创建任务失败 %s, %v", content, err)
			}
			writeToolCall(w, "end", "finish_turn", "{}")
		case last.Role == "user":
			var wake struct{ Type, TaskID, CreatorID, Prompt, ScheduledAt string }
			if err := json.Unmarshal([]byte(content), &wake); err != nil || wake.Type != "scheduled" || wake.TaskID == "" || wake.CreatorID != "42" || wake.Prompt != "提醒喝水" || wake.ScheduledAt == "" || string(req.ToolChoice) != `"required"` {
				t.Errorf("唤醒事件或工具选择错误 %s, %s", content, req.ToolChoice)
			}
			writeToolCall(w, "notify", "send_message", `{"segments":[{"type":"text","data":{"text":"该喝水了"}}]}`)
		default:
			writeToolCall(w, "done", "finish_turn", "{}")
		}
	}))
	defer model.Close()
	dir := t.TempDir()
	if restore {
		at := time.Now().Add(-time.Minute)
		job := scheduler.Job{
			ID: "restored", CreatorID: "42", Prompt: "提醒喝水", Enabled: true, NextRun: at,
			Space:    adapter.Space{Channel: "onebot", From: "group", ID: "123"},
			Schedule: scheduler.Schedule{Kind: scheduler.Once, At: at},
		}
		data, err := json.Marshal(map[string]scheduler.Job{job.ID: job})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(dir, ".cith"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".cith", "schedule.json"), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	conn := startCore(t, ctx, model.URL, dir)
	defer conn.CloseNow()
	if !restore {
		msg := `{"post_type":"message","message_type":"group","message_id":1,"group_id":123,"user_id":42,"self_id":99,"message":[{"type":"at","data":{"qq":"99"}},{"type":"text","data":{"text":"设个闹钟"}}]}`
		if err := conn.Write(ctx, websocket.MessageText, []byte(msg)); err != nil {
			t.Fatal(err)
		}
	}
	var reply struct {
		Params struct {
			Group   string `json:"group_id"`
			Message []struct{ Data struct{ Text string } }
		}
	}
	if err := wsjson.Read(ctx, conn, &reply); err != nil {
		t.Fatal(err)
	}
	if reply.Params.Group != "123" || len(reply.Params.Message) != 1 || reply.Params.Message[0].Data.Text != "该喝水了" {
		t.Fatalf("定时提醒未发往原会话 %+v", reply)
	}
}
