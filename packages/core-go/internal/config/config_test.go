package config

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestLoadConfig(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(cwd); err != nil {
			t.Fatal(err)
		}
	})
	write := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const base = `{"llmApiUrl":"http://localhost:8081/v1","chatModel":"test","aiApiKey":"test","targetUserId":[],`
	write("config.json", base+`"owner":["9007199254740993"]}`)
	write("custom.json", base+`"owner":["alice","42"],"enableOnebot":false,"wsPort":0,"toolTimeout":0,"web":{"port":9000}}`)
	cfg := LoadConfig("custom.json")
	if cfg == nil || !slices.Equal(cfg.Owner, []string{"alice", "42"}) || cfg.EnableOnebot ||
		cfg.ToolTimeout != 0 || cfg.Web.Port != 9000 || cfg.Web.Path != "/api/v1/ws" {
		t.Fatal("指定路径、配置覆盖或默认值错误")
	}
	if cfg := LoadConfig(""); cfg == nil || cfg.Owner[0] != "9007199254740993" {
		t.Fatal("工作目录默认路径或字符串 ID 解析错误")
	}
	path := filepath.Join(t.TempDir(), "invalid.json")
	if LoadConfig(path) != nil {
		t.Fatal("指定文件缺失时不应回退到其他文件")
	}
	for _, data := range []string{
		`{`, `null`, base + `"owner":1}`, base + `"owner":"alice"}`, base + `"owner":["alice",42]}`,
		base + `"owner":["your_owner_qq"]}`,
		base + `"owner":["1"],"wsPort":2145}`, base + `"owner":["1"],"wsPort":65536}`,
		base + `"owner":["1"],"shellGate":"invalid"}`, base + `"owner":["1"],"toolTimeout":-1}`,
		base + `"owner":["1"],"targetGroupId":null}`,
		`{"owner":["1"],"targetUserId":[],"aiApiKey":"test","chatModel":"test","llmApiUrl":"invalid"}`,
	} {
		write(path, data)
		if LoadConfig(path) != nil {
			t.Errorf("未拒绝无效配置 %s", data)
		}
		got, err := os.ReadFile(path)
		if err != nil || string(got) != data {
			t.Fatal("无效配置不应被覆盖")
		}
	}
}
