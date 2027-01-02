package onebot

import (
	"encoding/json"
	"fmt"
)

type ID string

func (id *ID) UnmarshalJSON(data []byte) error {
	if data[0] == '"' {
		return json.Unmarshal(data, (*string)(id))
	}
	var n *int64
	if err := json.Unmarshal(data, &n); err != nil {
		return err
	}
	if n == nil {
		*id = ""
	} else {
		*id = ID(data)
	}
	return nil
}

type Event struct {
	Time     int64  `json:"time"`
	SelfID   ID     `json:"self_id"`
	PostType string `json:"post_type"`
}

type MessageEvent struct {
	Event
	MessageType string          `json:"message_type"`
	SubType     string          `json:"sub_type"`
	MessageID   ID              `json:"message_id"`
	UserID      ID              `json:"user_id"`
	GroupID     ID              `json:"group_id,omitempty"`
	Anonymous   *Anonymous      `json:"anonymous,omitempty"`
	Message     json.RawMessage `json:"message"`
	RawMessage  string          `json:"raw_message"`
	Font        int             `json:"font"`
	Sender      Sender          `json:"sender"`
}

type Sender struct {
	UserID   ID     `json:"user_id"`
	Nickname string `json:"nickname"`
	Sex      string `json:"sex"`
	Age      int    `json:"age"`
	Card     string `json:"card"`
	Area     string `json:"area"`
	Level    string `json:"level"`
	Role     string `json:"role"`
	Title    string `json:"title"`
}

type Anonymous struct {
	ID   ID     `json:"id"`
	Name string `json:"name"`
	Flag string `json:"flag"`
}

type MessageSegment struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

func (m MessageEvent) Segments() ([]MessageSegment, error) {
	var segments []MessageSegment
	if err := json.Unmarshal(m.Message, &segments); err != nil {
		return nil, err
	}
	if segments == nil {
		return nil, fmt.Errorf("消息段数组为空值")
	}
	return segments, nil
}

type NoticeEvent struct {
	Event
	NoticeType string        `json:"notice_type"`
	SubType    string        `json:"sub_type"`
	GroupID    ID            `json:"group_id"`
	UserID     ID            `json:"user_id"`
	OperatorID ID            `json:"operator_id"`
	TargetID   ID            `json:"target_id"`
	MessageID  ID            `json:"message_id"`
	Duration   int64         `json:"duration"`
	HonorType  string        `json:"honor_type"`
	File       *UploadedFile `json:"file"`
}

type UploadedFile struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Size  int64  `json:"size"`
	BusID int64  `json:"busid"`
}

type RequestEvent struct {
	Event
	RequestType string `json:"request_type"`
	SubType     string `json:"sub_type"`
	GroupID     ID     `json:"group_id"`
	UserID      ID     `json:"user_id"`
	Comment     string `json:"comment"`
	Flag        string `json:"flag"`
}

type MetaEvent struct {
	Event
	MetaEventType string           `json:"meta_event_type"`
	SubType       string           `json:"sub_type"`
	Interval      int64            `json:"interval"`
	Status        *HeartbeatStatus `json:"status"`
}

type HeartbeatStatus struct {
	Online bool `json:"online"`
	Good   bool `json:"good"`
}

type ActionResponse struct {
	localPeer bool
	Status    string          `json:"status"`
	RetCode   int             `json:"retcode"`
	Data      json.RawMessage `json:"data"`
	Echo      json.RawMessage `json:"echo"`
	Message   string          `json:"message"`
	Wording   string          `json:"wording"`
}
