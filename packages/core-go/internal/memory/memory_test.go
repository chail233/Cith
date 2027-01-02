package memory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/chail233/Cith/packages/core-go/internal/config"
	"github.com/chail233/Cith/packages/core-go/internal/usage"
)

func loadConfig(t *testing.T, url string, dedicated bool, extra string) {
	t.Helper()
	var memoryModel string
	if dedicated {
		memoryModel = `,"gomory":{"provider":"local","model":"memory-model"}`
	}
	data := fmt.Sprintf(`{
		"onebot":{"owner":["1"],"targetUserId":[]},
		"providers":{"local":{"type":"openai-compatible","baseUrl":%q}},
		"models":{"chat":{"provider":"local","model":"chat-model"}%s},%s
	}`, url, memoryModel, extra)
	if err := os.WriteFile("test.json", []byte(data), 0600); err != nil || config.LoadConfig("test.json") == nil {
		t.Fatal("加载配置失败", err)
	}
}

func TestMemory(t *testing.T) {
	for _, dedicated := range []bool{true, false} {
		name := "chat-model"
		if dedicated {
			name = "memory-model"
		}
		t.Run(name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			ctx := t.Context()
			const history = "小林喜欢用 Go。"
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					Model    string
					Stream   bool
					Tools    []any
					Messages []struct {
						Role    string
						Content string
					}
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Model != name || req.Stream ||
					len(req.Tools) > 0 || len(req.Messages) < 2 || req.Messages[0].Role != "system" ||
					req.Messages[len(req.Messages)-1].Role != "user" {
					t.Error("模型选择或消息格式错误", err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				var reply string
				switch calls.Add(1) {
				case 1:
					if req.Messages[len(req.Messages)-1].Content != history {
						t.Error("未传递对话原文")
					}
					reply = `{"entities":[{"id":1,"type":"Person","name":"小林"},{"id":2,"type":"Technology","name":"Go"}],"memories":[{"subject":1,"relation":"使用","object":2},{"subject":1,"relation":"喜欢","object":2}]}`
				case 2:
					reply = `{"actions":[{"action":"ADD","subject":"小林","relation":"使用","object":"Go"},{"action":"ADD","subject":"小林","relation":"喜欢","object":"Go"}],"merges":[]}`
				default:
					t.Error("意外的模型调用")
				}
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprintf(w, `{"choices":[{"index":0,"message":{"role":"assistant","content":%q},"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":20,"total_tokens":120}}`, reply)
			}))
			defer server.Close()
			loadConfig(t, server.URL, dedicated, `"gomory":{"top_k":1,"forgetting_enabled":false,"max_memories":1}`)
			if err := Start(ctx); err != nil {
				t.Fatal(err)
			}
			defer Close()
			if err := Start(ctx); err != nil {
				t.Fatal(err)
			}
			if err := Push(ctx, "group:1", "  "); err == nil {
				t.Fatal("不应写入空历史")
			}
			if err := Push(ctx, "group:1", history); err != nil {
				t.Fatal(err)
			}
			if calls.Load() != 2 {
				t.Fatal("应分别调用抽取与更新模型")
			}
			graphPath := filepath.Join(t.TempDir(), "graph.html")
			if err := ExportHTML(ctx, graphPath); err != nil {
				t.Fatal(err)
			}
			graph, err := os.ReadFile(graphPath)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(graph, []byte(`"entity":"小林"`)) || !bytes.Contains(graph, []byte(`"relation":"使用"`)) ||
				bytes.Contains(graph, []byte(history)) || calls.Load() != 2 {
				t.Fatal("图谱应包含实体和关系，不包含来源原文，也不调用模型")
			}
			got, err := Query(ctx, []QueryInput{{Subject: " 小林 "}})
			if err != nil || len(got.Memories) != 1 {
				t.Fatalf("top_k 未生效：%+v %v", got, err)
			}
			if err := Close(); err != nil {
				t.Fatal(err)
			}
			if _, err := Query(ctx, []QueryInput{{Subject: "小林"}}); !errors.Is(err, ErrNotReady) {
				t.Fatal("关闭后仍可查询", err)
			}
			if err := Close(); err != nil {
				t.Fatal(err)
			}
			loadConfig(t, server.URL, dedicated, `"gomory":{"forgetting_enabled":false,"max_memories":1}`)
			if err := Start(ctx); err != nil {
				t.Fatal(err)
			}
			got, err = Query(ctx, []QueryInput{{Subject: "小林"}, {Object: "Go", Relation: "使用"}})
			if err != nil || len(got.Memories) != 2 || len(got.Messages) != 1 || got.Messages[0].Content != history ||
				got.Memories[0].SourceMessageID != got.Messages[0].ID || calls.Load() != 2 {
				t.Fatalf("重启后召回、去重或来源错误：%+v %v", got, err)
			}
			if _, err := os.Stat(".cith/gomory/gomory.db"); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat("config.json"); !os.IsNotExist(err) {
				t.Fatal("不应创建独立配置文件")
			}
			records := readUsage(t)
			if len(records) != 2 {
				t.Fatalf("应记录两次模型用量，实际 %d", len(records))
			}
			for _, r := range records {
				if r.SessionID != "group:1" || r.Purpose != "gomory" || r.Model != name || r.Provider != "local" || r.TotalTokens != 120 {
					t.Fatalf("用量归属有误：%+v", r)
				}
			}
		})
	}
}

func readUsage(t *testing.T) []usage.Record {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(usage.Dir, "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	var records []usage.Record
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var day []usage.Record
		if err := json.Unmarshal(data, &day); err != nil {
			t.Fatal(err)
		}
		records = append(records, day...)
	}
	return records
}

func TestConcurrentPush(t *testing.T) {
	t.Chdir(t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"choices":[{"index":0,"message":{"role":"assistant","content":%q},"finish_reason":"stop"}],"usage":{"total_tokens":25}}`,
			`{"entities":[],"memories":[]}`)
	}))
	defer server.Close()
	loadConfig(t, server.URL, false, `"enableLongTermMemory":true`)
	if err := Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer Close()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := Push(ctx, "canceled", "取消"); !errors.Is(err, context.Canceled) {
		t.Fatal("取消后不应仍然写入", err)
	}
	if _, err := Query(t.Context(), []QueryInput{{Relation: "使用"}}); err == nil {
		t.Fatal("缺少实体的查询应失败")
	}
	var wg sync.WaitGroup
	for i := range 6 {
		wg.Go(func() {
			if err := Push(t.Context(), fmt.Sprint(i), "你好"); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	seen := map[string]int{}
	for _, record := range readUsage(t) {
		seen[record.SessionID]++
	}
	for i := range 6 {
		if seen[fmt.Sprint(i)] != 1 {
			t.Fatalf("并发用量归属错误：%v", seen)
		}
	}
}

func TestDisabledAndInvalidConfig(t *testing.T) {
	t.Chdir(t.TempDir())
	ctx := context.Background()
	defer Close()
	loadConfig(t, "http://localhost", false, `"enableLongTermMemory":false`)
	if err := Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := Push(ctx, "1", "一条消息"); !errors.Is(err, ErrNotReady) {
		t.Fatal(err)
	}
	loadConfig(t, "http://localhost", false, `"gomory":{"top_k":-1}`)
	if err := Start(ctx); err == nil {
		t.Fatal("应拒绝非法配置")
	}
	if _, err := os.Stat(".cith/gomory"); !os.IsNotExist(err) {
		t.Fatal("禁用或配置无效时不应创建数据库")
	}
}
