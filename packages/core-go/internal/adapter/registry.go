package adapter

import "sync"

var registry sync.Map // channel -> Adapter

// Register 按通道注册适配器，同名注册会替换原实例。
func Register(channel string, a Adapter) {
	registry.Store(channel, a)
}

// Get 按 Space.Channel 查找适配器，注册状态与连接状态相互独立。
func Get(channel string) (Adapter, bool) {
	value, _ := registry.Load(channel)
	a, ok := value.(Adapter)
	return a, ok
}

func Unregister(channel string) {
	registry.Delete(channel)
}
