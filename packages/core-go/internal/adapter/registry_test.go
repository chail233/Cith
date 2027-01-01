package adapter

import "testing"

func TestRegistry(t *testing.T) {
	type stub struct{ Adapter }
	first, second := &stub{}, &stub{}
	defer Unregister("a")
	defer Unregister("b")

	Register("a", first)
	Register("b", second)
	if got, ok := Get("a"); !ok || got != first {
		t.Fatal("未找到对应通道的适配器")
	}
	Register("a", second)
	if got, ok := Get("a"); !ok || got != second {
		t.Fatal("同名注册应替换原实例")
	}
	Unregister("a")
	if got, ok := Get("a"); ok || got != nil {
		t.Fatal("注销后仍能查到适配器")
	}
	if got, ok := Get("b"); !ok || got != second {
		t.Fatal("注销一个通道不应影响其他通道")
	}
}
