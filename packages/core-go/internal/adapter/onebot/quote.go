package onebot

import (
	"context"
	"encoding/json"
	"strconv"
)

type quotedMessage struct {
	MessageEvent
	TargetID ID `json:"target_id"`
}

// 获取失败、原消息已撤回或无法确认所属会话时，保留原来的 reply.id。
func (in *incoming) expandReply(ctx context.Context, data map[string]any) {
	id, _ := data["id"].(string)
	number, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return
	}
	resp, err := in.server.CallAction(ctx, "get_msg", map[string]int64{"message_id": number})
	if err != nil {
		return
	}
	var original quotedMessage
	if json.Unmarshal(resp.Data, &original) != nil || !in.sameSpace(original) {
		return
	}
	if original.MessageID != "" && string(original.MessageID) != id {
		return
	}
	original.MessageID = ID(id)
	if msg := in.nestedMessage(ctx, original.MessageEvent, 0); msg != nil {
		data["original"] = msg
	}
}

func (in *incoming) sameSpace(msg quotedMessage) bool {
	if msg.SelfID != "" && in.selfID != "" && msg.SelfID != in.selfID {
		return false
	}
	peer := ID(in.space.ID)
	switch in.space.From {
	case "group":
		return msg.GroupID == peer && (msg.MessageType == "" || msg.MessageType == "group")
	case "user":
		if msg.GroupID != "" && msg.GroupID != "0" || msg.MessageType != "" && msg.MessageType != "private" {
			return false
		}
		sender := msg.Sender.UserID
		if sender == "" {
			sender = msg.UserID
		}
		if sender == peer {
			return msg.TargetID == "" || msg.TargetID == in.selfID
		}
		// 引用机器人发出的私聊时，以收件人确认对端。
		return sender != "" && sender == in.selfID && (msg.TargetID == peer || msg.TargetID == "" && msg.UserID == peer)
	}
	return false
}
