package onebot

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"

	"github.com/chail233/Cith/packages/core-go/internal/adapter"
)

type replyAction struct {
	Action string         `json:"action"`
	Params map[string]any `json:"params"`
}

// 普通段保持在同一条消息中，语音、卡片和合并转发各自独立发送。
// 先完成整批转换，避免后面的非法段导致前面的内容被提前发出。
func replyActions(space adapter.Space, message []adapter.MessageSegment) ([]replyAction, error) {
	target := map[string]any{}
	switch space.From {
	case "user":
		target["message_type"] = "private"
		target["user_id"] = space.ID
	case "group":
		target["message_type"] = "group"
		target["group_id"] = space.ID
	default:
		return nil, fmt.Errorf("未知的 OneBot 会话类型 %q", space.From)
	}

	var actions []replyAction
	for len(message) > 0 {
		n := 1
		if !standalone(message[0].Type) {
			for n < len(message) && !standalone(message[n].Type) {
				n++
			}
		}
		if len(actions) > 0 && message[0].Type == "reply" {
			return nil, fmt.Errorf("引用段必须位于消息开头")
		}
		params := maps.Clone(target)
		action := "send_msg"
		if message[0].Type == "forward" {
			nodes, err := forwardNodes(message[0].Data["messageIds"])
			if err != nil {
				return nil, err
			}
			action = "send_forward_msg"
			params["messages"] = nodes
		} else {
			segments, err := replySegments(message[:n], space.From == "group")
			if err != nil {
				return nil, err
			}
			params["message"] = segments
		}
		actions = append(actions, replyAction{Action: action, Params: params})
		message = message[n:]
	}
	return actions, nil
}

func standalone(kind string) bool {
	return kind == "voice" || kind == "link_card" || kind == "forward"
}

func forwardNodes(value any) ([]adapter.MessageSegment, error) {
	// 工具参数解码后是 []any，直接调用适配器时也接受 []string。
	ids, _ := value.([]string)
	if values, ok := value.([]any); ok {
		ids = make([]string, len(values))
		for i, v := range values {
			ids[i], _ = v.(string)
		}
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("合并转发需要至少一个消息 ID")
	}
	nodes := make([]adapter.MessageSegment, len(ids))
	for i, id := range ids {
		if strings.TrimSpace(id) == "" {
			return nil, fmt.Errorf("转发的消息 ID 不能为空")
		}
		nodes[i] = adapter.MessageSegment{Type: "node", Data: map[string]any{"id": id}}
	}
	return nodes, nil
}

// NapCat 不支持直接发送 share 段，使用固定的 QQ 链接卡片模板。
func linkCard(data map[string]any) (adapter.MessageSegment, error) {
	title, _ := data["title"].(string)
	link, _ := data["url"].(string)
	description, _ := data["description"].(string)
	image, _ := data["image"].(string)
	if strings.TrimSpace(title) == "" || !validHTTPURL(link) || (image != "" && !validHTTPURL(image)) {
		return adapter.MessageSegment{}, fmt.Errorf("链接卡片需要标题，跳转和封面链接必须是有效的 HTTP 或 HTTPS 地址")
	}
	card, err := json.Marshal(map[string]any{
		"app":    "com.tencent.structmsg",
		"view":   "news",
		"ver":    "0.0.0.1",
		"prompt": "[分享] " + title,
		"meta": map[string]any{"news": map[string]string{
			"title": title, "jumpUrl": link, "desc": description, "preview": image,
		}},
	})
	if err != nil {
		return adapter.MessageSegment{}, err
	}
	return adapter.MessageSegment{Type: "json", Data: map[string]any{"data": string(card)}}, nil
}
