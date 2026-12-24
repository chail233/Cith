package adapter

// TextCap 定义纯文本段。
func TextCap() ReplySegment {
	return ReplySegment{
		Type:        "text",
		Description: "一段文本消息。多条消息就拆成多个 text 段，模拟真人连发。最后不用加句号",
		Data: objectSchema(map[string]any{
			"text": map[string]any{"type": "string", "description": "文本内容"},
		}, "text"),
	}
}

// ImageCap 定义图片和表情包段。
func ImageCap() ReplySegment {
	return ReplySegment{
		Type:        "image",
		Description: "发送一张图片或表情包。网络链接填 media.uri，本地路径填 media.localPath，二选一",
		Data:        objectSchema(map[string]any{"media": mediaProperties()}, "media"),
	}
}

// FileCap 定义文件段，展示文件名可选。
func FileCap() ReplySegment {
	return ReplySegment{
		Type:        "file",
		Description: "发送一个文件。media 指向本地路径或网络链接，name 为展示用文件名",
		Data: objectSchema(map[string]any{
			"media": mediaProperties(),
			"name":  map[string]any{"type": "string", "description": "文件名，如 报告.pdf"},
		}, "media"),
	}
}

// VoiceCap 定义语音段。
func VoiceCap() ReplySegment {
	return ReplySegment{
		Type:        "voice",
		Description: "发送一条语音。media 指向本地音频文件或网络链接，建议使用 MP3",
		Data:        objectSchema(map[string]any{"media": mediaProperties()}, "media"),
	}
}

func mediaProperties() map[string]any {
	return objectSchema(map[string]any{
		"uri":       map[string]any{"type": "string", "description": "http(s) 网络链接"},
		"localPath": map[string]any{"type": "string", "description": "本地路径（相对 Core 目录或绝对路径）"},
	})
}

func objectSchema(properties map[string]any, required ...string) map[string]any {
	schema := map[string]any{
		"type":                 "object",
		"properties":           properties,
		"additionalProperties": false,
	}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}
