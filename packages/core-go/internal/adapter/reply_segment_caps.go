package adapter

import (
	"charm.land/fantasy"
	"charm.land/fantasy/schema"
)

// ReplyCapabilities 按通道声明的顺序组装 send_message 工具定义。
func ReplyCapabilities(caps ...fantasy.Schema) fantasy.ToolInfo {
	segments := map[string]any{
		"type":        "array",
		"description": "按发送顺序排列的消息段，空数组表示不发送消息",
	}
	switch len(caps) {
	case 0:
		segments["items"] = map[string]any{}
		segments["maxItems"] = 0
	case 1:
		segments["items"] = segmentParameters(caps[0])
	default:
		variants := make([]any, len(caps))
		for i, capa := range caps {
			variants[i] = segmentParameters(capa)
		}
		segments["items"] = map[string]any{"oneOf": variants}
	}
	return fantasy.ToolInfo{
		Name:        "send_message",
		Description: "向当前会话发送一条或多条消息段",
		Parameters:  map[string]any{"segments": segments},
		Required:    []string{"segments"},
	}
}

// 转为工具参数时保留消息段及其嵌套对象的字段限制。
func segmentParameters(segment fantasy.Schema) map[string]any {
	params := schema.ToMap(segment)
	closeObjects(params)
	return params
}

func closeObjects(node map[string]any) {
	if node["type"] == "object" {
		node["additionalProperties"] = false
	}
	properties, _ := node["properties"].(map[string]any)
	for _, property := range properties {
		if child, ok := property.(map[string]any); ok {
			closeObjects(child)
		}
	}
}

func segmentSchema(kind, description string, data fantasy.Schema) fantasy.Schema {
	return fantasy.Schema{
		Type:        "object",
		Description: description,
		Properties: map[string]*fantasy.Schema{
			"type": {Type: "string", Enum: []any{kind}},
			"data": &data,
		},
		Required: []string{"type", "data"},
	}
}

// TextCap 定义纯文本段。
func TextCap() fantasy.Schema {
	return segmentSchema("text", "一段文本消息。多条消息就拆成多个 text 段，模拟真人连发。最后不用加句号", fantasy.Schema{
		Type: "object",
		Properties: map[string]*fantasy.Schema{
			"text": {Type: "string", Description: "文本内容"},
		},
		Required: []string{"text"},
	})
}

// ImageCap 定义图片和表情包段。
func ImageCap() fantasy.Schema {
	return segmentSchema("image", "发送一张图片或表情包。网络链接填 media.uri，本地路径填 media.localPath，二选一", mediaData())
}

// VideoCap 定义视频段。
func VideoCap() fantasy.Schema {
	return segmentSchema("video", "发送一个视频。网络链接填 media.uri，本地路径填 media.localPath，二选一", mediaData())
}

// ReplyCap 定义引用回复段。
func ReplyCap() fantasy.Schema {
	return segmentSchema("reply", "引用当前会话的一条消息。只能放在第一段，后面必须跟上回复内容", fantasy.Schema{
		Type: "object",
		Properties: map[string]*fantasy.Schema{
			"id": {Type: "string", Description: "被引用消息的 messageId，原样填写"},
		},
		Required: []string{"id"},
	})
}

// FileCap 定义文件段，展示文件名可选。
func FileCap() fantasy.Schema {
	data := mediaData()
	data.Properties["name"] = &fantasy.Schema{Type: "string", Description: "文件名，如 报告.pdf"}
	return segmentSchema("file", "发送一个文件。media 指向本地路径或网络链接，name 为展示用文件名", data)
}

// VoiceCap 定义语音段。
func VoiceCap() fantasy.Schema {
	return segmentSchema("voice", "发送一条语音。media 指向本地音频文件或网络链接，建议使用 MP3", mediaData())
}

func mediaData() fantasy.Schema {
	return fantasy.Schema{
		Type: "object",
		Properties: map[string]*fantasy.Schema{
			"media": {
				Type: "object",
				Properties: map[string]*fantasy.Schema{
					"uri":       {Type: "string", Description: "http(s) 网络链接"},
					"localPath": {Type: "string", Description: "本地路径（相对 Core 目录或绝对路径）"},
				},
			},
		},
		Required: []string{"media"},
	}
}
