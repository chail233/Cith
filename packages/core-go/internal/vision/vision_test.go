package vision

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/config"
	"github.com/chail233/Cith/packages/core-go/internal/usage"
)

func TestImageStore(t *testing.T) {
	t.Chdir(t.TempDir())
	space := adapter.Space{Channel: "onebot", From: "group", ID: "1"}
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 20, 10))); err != nil {
		t.Fatal(err)
	}
	path, err := Save(space, buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	data, err := Read(space, path)
	if err != nil || !bytes.Equal(data, buf.Bytes()) {
		t.Fatal("读取会话图片失败", err)
	}
	if _, err := Read(adapter.Space{ID: "1"}, path); err == nil {
		t.Fatal("允许跨会话读取")
	}
	for _, p := range []string{"../config.json", path + "/../../config.json", "https://example.org/a"} {
		if _, err := Read(space, p); err == nil {
			t.Fatal("接受了非法路径", p)
		}
	}
	if _, err := Save(space, []byte("not an image")); err == nil {
		t.Fatal("接受了无效图片")
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("访问了本机地址") }))
	defer ts.Close()
	if _, err := Download(t.Context(), space, ts.URL); err == nil {
		t.Fatal("未拦截本机地址")
	}
}

func TestVisionRouting(t *testing.T) {
	t.Chdir(t.TempDir())
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model    string
			Messages []json.RawMessage
			Tools    []any
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Model != "reader" ||
			len(body.Tools) != 0 || len(body.Messages) != 1 || !bytes.Contains(body.Messages[0], []byte("哪一行")) ||
			!bytes.Contains(body.Messages[0], []byte("data:image/png;base64,")) {
			t.Errorf("识图请求错误 %+v %v", body, err)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"index":0,"message":{"role":"assistant","content":"第 3 行"},"finish_reason":"stop"}],"usage":{"prompt_tokens":300,"completion_tokens":6,"total_tokens":306}}`)
	}))
	defer ts.Close()
	for _, tc := range []struct {
		native bool
		extra  string
		want   string
	}{
		{false, "", "未配置"},
		{false, `,"vision":{"provider":"test","model":"reader"}`, "第 3 行"},
		{true, `,"vision":{"provider":"test","model":"reader"}`, "image/png"},
	} {
		cfg := fmt.Sprintf(`{"onebot":{"owner":["42"],"targetUserId":[]},"providers":{"test":{"type":"openai-compatible","baseUrl":%q}},"models":{"chat":{"provider":"test","model":"chat","vision":%t}%s}}`, ts.URL, tc.native, tc.extra)
		if err := os.WriteFile("test.json", []byte(cfg), 0600); err != nil || config.LoadConfig("test.json") == nil {
			t.Fatal("加载配置失败", err)
		}
		out := View(t.Context(), "onebot:user:42", img.Bytes(), "哪一行")
		if tc.native {
			if out.MediaType != tc.want || !bytes.Equal(out.Data, img.Bytes()) {
				t.Fatal("未向主模型返回原图")
			}
		} else if !strings.Contains(out.Content, tc.want) || len(out.Data) != 0 || out.IsError != (tc.extra == "") {
			t.Fatalf("识图结果有误 %+v", out)
		}
	}
	files, err := filepath.Glob(filepath.Join(usage.Dir, "*.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("缺少识图用量文件：%v %v", files, err)
	}
	data, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	var records []usage.Record
	if err := json.Unmarshal(data, &records); err != nil || len(records) != 1 {
		t.Fatalf("只有独立识图应单独计数：%s %v", data, err)
	}
	r := records[0]
	if r.Purpose != usage.Vision || r.Provider != "test" || r.Model != "reader" || r.SessionID != "onebot:user:42" || r.InputTokens != 300 || r.OutputTokens != 6 {
		t.Fatalf("识图用量错误：%+v", r)
	}
}

func TestImageDownloadAndResize(t *testing.T) {
	t.Chdir(t.TempDir())
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4096, 24))); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/large":
			w.Header().Set("Content-Length", fmt.Sprint(maxBytes+1))
		case "/picture":
			w.Write(buf.Bytes())
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()
	// 仅在本测试使用允许本机地址的客户端。
	old := imageClient
	imageClient = ts.Client()
	defer func() { imageClient = old }()
	space := adapter.Space{ID: "test"}
	for _, route := range []string{"/large", "/missing"} {
		if _, err := Download(t.Context(), space, ts.URL+route); err == nil {
			t.Fatal("未拒绝异常图片", route)
		}
	}
	path, err := Download(t.Context(), space, ts.URL+"/picture")
	if err != nil {
		t.Fatal(err)
	}
	data, err := Read(space, path)
	if err != nil {
		t.Fatal(err)
	}
	resized, mime, err := prepare(data)
	if err != nil || mime != "image/jpeg" {
		t.Fatal("大图转换失败", err)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(resized))
	if err != nil || cfg.Width != 2048 || cfg.Height != 12 {
		t.Fatal("缩放比例有误", cfg, err)
	}
}
