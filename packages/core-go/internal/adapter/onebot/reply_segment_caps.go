package onebot

import (
	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/adapter"
)

// replyCap 定义引用回复段。
func replyCap() fantasy.Schema {
	return adapter.SegmentSchema("reply", "引用当前会话的一条消息。只能放在第一段，后面必须跟上回复内容", fantasy.Schema{
		Type: "object",
		Properties: map[string]*fantasy.Schema{
			"id": {Type: "string", Description: "被引用消息的 messageId，原样填写"},
		},
		Required: []string{"id"},
	})
}

// mentionCap 定义群聊提醒段。
func mentionCap() fantasy.Schema {
	return adapter.SegmentSchema("mention", "在群聊中 @ 成员，可与正文一起发送", fantasy.Schema{
		Type: "object",
		Properties: map[string]*fantasy.Schema{
			"id": {Type: "string", Description: "成员 ID，all 表示全体成员"},
		},
		Required: []string{"id"},
	})
}

// forwardCap 定义按消息 ID 合并转发的消息段。
func forwardCap() fantasy.Schema {
	return adapter.SegmentSchema("forward", "将当前会话的已有消息按顺序合并转发，单独发送", fantasy.Schema{
		Type: "object",
		Properties: map[string]*fantasy.Schema{
			"messageIds": {Type: "array", Items: &fantasy.Schema{Type: "string"}, Description: "要转发的 messageId 列表，不能为空"},
		},
		Required: []string{"messageIds"},
	})
}

// linkCardCap 定义链接分享卡片。
func linkCardCap() fantasy.Schema {
	return adapter.SegmentSchema("link_card", "发送一张链接分享卡片，单独发送", fantasy.Schema{
		Type: "object",
		Properties: map[string]*fantasy.Schema{
			"title":       {Type: "string", Description: "卡片标题"},
			"url":         {Type: "string", Description: "点击跳转的 HTTP(S) 链接"},
			"description": {Type: "string", Description: "卡片摘要"},
			"image":       {Type: "string", Description: "封面图 HTTP(S) 链接"},
		},
		Required: []string{"title", "url"},
	})
}
