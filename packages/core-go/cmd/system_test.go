package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chail233/Cith/packages/core-go/internal/usage"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// 模拟 OpenAI 兼容接口，用实际收到的工具回执和摘要请求同步各轮测试。
func startTestModel(t *testing.T, ctx context.Context) (string, <-chan struct{}, <-chan struct{}) {
	t.Helper()
	finished := make(chan struct{}, 1)
	summarized := make(chan struct{}, 1)
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model      string
			Stream     bool
			ToolChoice json.RawMessage `json:"tool_choice"`
			Tools      []struct {
				Function struct {
					Name       string
					Parameters json.RawMessage
				}
			}
			Messages []struct {
				Role       string
				Content    json.RawMessage
				ToolCallID string `json:"tool_call_id"`
				ToolCalls  []struct {
					ID       string
					Function struct{ Name, Arguments string }
				} `json:"tool_calls"`
			}
		}
		if r.URL.Path != "/v1/chat/completions" || json.NewDecoder(r.Body).Decode(&req) != nil ||
			req.Model != "test-chat" || len(req.Messages) == 0 {
			t.Error("模型请求路径、模型名或消息列表错误")
			http.Error(w, "请求错误", http.StatusBadRequest)
			return
		}
		last := req.Messages[len(req.Messages)-1]
		var content string
		if err := json.Unmarshal(last.Content, &content); err != nil {
			t.Errorf("读取模型消息失败: %v", err)
		}
		var history strings.Builder
		for _, msg := range req.Messages[:len(req.Messages)-1] {
			history.Write(msg.Content)
			for _, call := range msg.ToolCalls {
				history.WriteString(call.Function.Arguments)
			}
		}
		if !req.Stream {
			if !strings.Contains(history.String(), "记住青竹") ||
				!strings.Contains(history.String(), "已记住") || strings.Contains(history.String(), "还记得吗") {
				t.Error("摘要应只包含第一轮对话和回复")
			}
			w.Header().Set("Content-Type", "application/json")
			if last.Role == "user" {
				if len(req.Tools) != 1 || req.Tools[0].Function.Name != "manage_notes" ||
					!strings.Contains(content, "后台摘要") || !strings.Contains(content, "manage_notes") {
					t.Error("摘要第一步应只允许管理笔记")
				}
				fmt.Fprint(w, `{"choices":[{"index":0,"message":{"role":"assistant","content":null,"tool_calls":[{"id":"note-1","type":"function","function":{"name":"manage_notes","arguments":"{\"action\":\"add\",\"content\":\"我会核对每条回执。\"}"}}]},"finish_reason":"tool_calls"}]}`)
				return
			}
			if last.Role != "tool" || last.ToolCallID != "note-1" || !strings.Contains(content, "已处理笔记") || len(req.Tools) != 0 {
				t.Error("笔记回执应配对，生成最终摘要时应禁用工具")
			}
			fmt.Fprint(w, `{"choices":[{"index":0,"message":{"role":"assistant","content":"用户选择了青竹"},"finish_reason":"stop"}],"usage":{"prompt_tokens":40,"completion_tokens":5,"total_tokens":45}}`)
			select {
			case summarized <- struct{}{}:
			case <-ctx.Done():
			}
			return
		}

		hasMemory := false
		for _, tool := range req.Tools {
			if tool.Function.Name == "manage_notes" {
				t.Error("普通聊天不应暴露笔记维护工具")
			}
			if tool.Function.Name == "get_memory" {
				hasMemory = true
				for _, key := range []string{"queries", "subject", "relation", "object"} {
					if !bytes.Contains(tool.Function.Parameters, []byte(`"`+key+`"`)) {
						t.Errorf("get_memory 参数缺少 %s，实际为 %s", key, tool.Function.Parameters)
					}
				}
			}
		}
		if !hasMemory {
			t.Error("长期记忆启动后聊天模型缺少 get_memory")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if last.Role == "tool" {
			if len(req.Messages) < 2 || len(req.Messages[len(req.Messages)-2].ToolCalls) != 1 {
				t.Error("工具回执缺少对应的调用")
				http.Error(w, "回执错误", http.StatusBadRequest)
				return
			}
			call := req.Messages[len(req.Messages)-2].ToolCalls[0]
			if call.Function.Name != "send_message" || last.ToolCallID != call.ID ||
				content != "消息已提交" || string(req.ToolChoice) != `"required"` {
				t.Errorf("发送回执或后续工具选择错误: %s %s %s", last.ToolCallID, content, req.ToolChoice)
				http.Error(w, "回执错误", http.StatusBadRequest)
				return
			}
			writeToolCall(w, "finish-"+call.ID, "finish_turn", "{}")
			select {
			case finished <- struct{}{}:
			case <-ctx.Done():
			}
			return
		}

		var choice struct{ Function struct{ Name string } }
		var user struct {
			ID, Name, MessageID string
			Message             []struct {
				Type string
				Data struct {
					IsSelf bool
					Text   string
				}
			}
		}
		if last.Role != "user" || json.Unmarshal([]byte(content), &user) != nil ||
			user.ID != "42" || user.Name != "小明" || len(user.Message) != 2 ||
			user.Message[0].Type != "mention" || !user.Message[0].Data.IsSelf ||
			json.Unmarshal(req.ToolChoice, &choice) != nil || choice.Function.Name != "send_message" {
			t.Errorf("用户消息归一化或回复工具选择错误: %s", content)
			http.Error(w, "消息错误", http.StatusBadRequest)
			return
		}
		reply := ""
		switch user.MessageID {
		case "1":
			if user.Message[1].Data.Text != "记住青竹" {
				t.Error("第一轮消息内容错误")
			}
			reply = "已记住"
		case "2":
			if user.Message[1].Data.Text != "还记得吗" || !strings.Contains(history.String(), "记住青竹") ||
				!strings.Contains(history.String(), "已记住") || !strings.Contains(history.String(), "本轮已结束") {
				t.Error("同群追问缺少第一轮消息、回复或结束回执")
			}
			reply = "青竹"
		case "3":
			if !strings.Contains(string(req.Messages[0].Content), "我会核对每条回执。") {
				t.Error("新会话系统提示词没有读到全局笔记")
			}
			if strings.Contains(history.String(), "青竹") || strings.Contains(history.String(), "还记得吗") {
				t.Error("另一个群收到了前一个群的历史或摘要")
			}
			reply = "新会话"
		default:
			t.Errorf("意外的消息 ID %q", user.MessageID)
		}
		writeToolCall(w, "send-"+user.MessageID, "send_message", fmt.Sprintf(`{"segments":[{"type":"text","data":{"text":%q}}]}`, reply))
	}))
	t.Cleanup(model.Close)
	return model.URL, finished, summarized
}

func TestCoreSystem(t *testing.T) {
	// 子进程复用已编译的测试程序，直接运行 Core 入口，保留 -race 检测。
	if flag.Arg(0) == "run-core" {
		os.Args = append(os.Args[:1], flag.Args()[1:]...)
		main()
		return
	}

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	modelURL, finished, summarized := startTestModel(t, ctx)
	dir := t.TempDir()
	conn := startCore(t, ctx, modelURL, dir)
	defer conn.CloseNow()

	for _, tc := range []struct {
		id, group  int
		text, want string
	}{
		{1, 123, "记住青竹", "已记住"},
		{2, 123, "还记得吗", "青竹"},
		{3, 456, "你好", "新会话"},
	} {
		event := fmt.Sprintf(`{"post_type":"message","message_type":"group","message_id":%d,"group_id":%d,
			"self_id":99,"user_id":42,"sender":{"nickname":"原昵称"},"message":[
			{"type":"at","data":{"qq":"99"}},{"type":"text","data":{"text":%q}}]}`, tc.id, tc.group, tc.text)
		if err := conn.Write(ctx, websocket.MessageText, []byte(event)); err != nil {
			t.Fatal(err)
		}
		var reply struct {
			Action string
			Params struct {
				Kind    string `json:"message_type"`
				Group   string `json:"group_id"`
				Message []struct {
					Type string
					Data struct{ Text string }
				}
			}
		}
		if err := wsjson.Read(ctx, conn, &reply); err != nil {
			t.Fatalf("等待第 %d 条回复失败: %v", tc.id, err)
		}
		p := reply.Params
		if reply.Action != "send_msg" || p.Kind != "group" || p.Group != fmt.Sprint(tc.group) ||
			len(p.Message) != 1 || p.Message[0].Type != "text" || p.Message[0].Data.Text != tc.want {
			t.Fatalf("第 %d 条 OneBot 回复错误: %+v", tc.id, reply)
		}
		select {
		case <-finished:
		case <-ctx.Done():
			t.Fatalf("第 %d 轮未收到工具回执", tc.id)
		}
		if tc.id == 2 {
			select {
			case <-summarized:
			case <-ctx.Done():
				t.Fatal("第二轮结束后没有触发后台摘要")
			}
		}
	}
	checkModelUsage(t, ctx, dir)
	for _, name := range []string{"prompt/system.md", "prompt/personality.md", "skills/skill-manager/SKILL.md", "gomory/gomory.db"} {
		if _, err := os.Stat(filepath.Join(dir, ".cith", name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{"data", ".cith/data", ".cith/config.json"} {
		if _, err := os.Stat(filepath.Join(dir, path)); !os.IsNotExist(err) {
			t.Errorf("指定配置启动时不应创建 %s", path)
		}
	}
}

func TestCoreSessionRestart(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	dir := t.TempDir()
	modelURL, finished, summarized := startTestModel(t, ctx)
	// 两个子测试使用同一数据目录，前一个 Core 退出后再启动下一个。
	for i, text := range []string{"记住青竹", "还记得吗"} {
		if !t.Run(text, func(t *testing.T) {
			runCtx, stop := context.WithCancel(ctx)
			defer stop()
			conn := startCore(t, runCtx, modelURL, dir)
			defer conn.CloseNow()
			msg := fmt.Sprintf(`{"post_type":"message","message_type":"group","message_id":%d,"group_id":123,"user_id":42,"self_id":99,
				"message":[{"type":"at","data":{"qq":"99"}},{"type":"text","data":{"text":%q}}]}`, i+1, text)
			if err := conn.Write(ctx, websocket.MessageText, []byte(msg)); err != nil {
				t.Fatal(err)
			}
			select {
			case <-finished:
			case <-ctx.Done():
				t.Fatal("等待回复工具回执超时")
			}
			if i == 1 {
				select {
				case <-summarized:
				case <-ctx.Done():
					t.Fatal("恢复会话后未触发摘要")
				}
				return
			}
			// 模型发出 finish_turn 后，等完整工具回执落盘再停止进程。
			for {
				files, _ := filepath.Glob(filepath.Join(dir, ".cith", "sessions", "*.json"))
				if len(files) == 1 {
					data, err := os.ReadFile(files[0])
					if err == nil && bytes.Contains(data, []byte("本轮已结束")) {
						return
					}
				}
				select {
				case <-ctx.Done():
					t.Fatal("等待会话快照超时")
				case <-time.After(20 * time.Millisecond):
				}
			}
		}) {
			return
		}
	}
}

func writeToolCall(w http.ResponseWriter, id, name, args string) {
	fmt.Fprintf(w, `data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":%q,"type":"function","function":{"name":%q,"arguments":%q}}]},"finish_reason":"tool_calls"}]}`+"\n\n", id, name, args)
	fmt.Fprint(w, `data: {"choices":[],"usage":{"prompt_tokens":100,"prompt_tokens_details":{"cached_tokens":80},"completion_tokens":10,"total_tokens":110}}`+"\n\ndata: [DONE]\n\n")
}

// 三轮对话各有两步流式调用，第二轮结束后另有一次后台摘要。
func checkModelUsage(t *testing.T, ctx context.Context, dir string) {
	t.Helper()
	for {
		var records []usage.Record
		files, err := filepath.Glob(filepath.Join(dir, usage.Dir, "*.json"))
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range files {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var day []usage.Record
			if err := json.Unmarshal(data, &day); err != nil {
				t.Fatal(err)
			}
			records = append(records, day...)
		}
		if len(records) >= 7 {
			counts := map[string]int{}
			for _, r := range records {
				if r.Provider != "local" || r.Model != "test-chat" || !r.Reported || r.Time.IsZero() || r.DurationMS < 0 {
					t.Fatalf("请求元数据错误：%+v", r)
				}
				switch r.Purpose {
				case usage.Chat:
					if r.InputTokens != 100 || r.CacheReadTokens != 80 || r.OutputTokens != 10 || r.TotalTokens != 110 {
						t.Fatalf("流式用量错误：%+v", r)
					}
				case usage.Summary:
					if r.InputTokens != 40 || r.OutputTokens != 5 || r.TotalTokens != 45 {
						t.Fatalf("摘要用量错误：%+v", r)
					}
				}
				counts[r.SessionID+"/"+string(r.Purpose)]++
			}
			if len(records) != 7 || counts["onebot:group:123/chat"] != 4 || counts["onebot:group:456/chat"] != 2 || counts["onebot:group:123/summary"] != 1 {
				t.Fatalf("会话或请求计数错误：%v", counts)
			}
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("等待用量写入超时，已记录 %d 条", len(records))
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func startCore(t *testing.T, ctx context.Context, modelURL, dir string) *websocket.Conn {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	defer listener.Close()
	cfg := fmt.Sprintf(`{
		"wsPort":%d,"selfId":"99","owner":["42"],"members":{"42":"小明"},"targetGroupId":["123","456"],
		"chatSummaryThresholdTokens":1,"llmTimeout":5000,
		"providers":{"local":{"type":"openai-compatible","baseUrl":"%s/v1"}},
		"models":{"chat":{"provider":"local","model":"test-chat"}}
	}`, port, modelURL)
	if err := os.WriteFile(filepath.Join(dir, "test.json"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, exe, "-test.run=^TestCoreSystem$", "--", "run-core", "-config", "test.json")
	cmd.Dir = dir
	var logs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &logs, &logs
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	t.Cleanup(func() {
		<-done
		if strings.Contains(logs.String(), "WARNING: DATA RACE") {
			t.Error("Core 子进程检测到数据竞争")
		}
		if t.Failed() {
			t.Logf("Core 日志\n%s", logs.String())
		}
	})
	url := fmt.Sprintf("ws://127.0.0.1:%d/onebot/v11/ws", port)
	for {
		conn, _, err := websocket.Dial(ctx, url, nil)
		if err == nil {
			return conn
		}
		select {
		case <-done:
			t.Fatal("Core 启动后提前退出")
		case <-ctx.Done():
			t.Fatalf("等待 OneBot 服务超时: %v", err)
		case <-time.After(25 * time.Millisecond):
		}
	}
}
