package memory

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

type QueryInput struct {
	Subject  string `json:"subject,omitempty"`
	Relation string `json:"relation,omitempty"`
	Object   string `json:"object,omitempty"`
}

type Memory struct {
	Subject         string  `json:"subject"`
	Relation        string  `json:"relation"`
	Object          string  `json:"object"`
	Weight          float64 `json:"weight"`
	Time            int64   `json:"time"` // Unix 秒
	SourceMessageID int     `json:"sourceMessageId"`
}

type SourceMessage struct {
	ID      int    `json:"id"`
	Content string `json:"content"`
}

type QueryResult struct {
	Memories []Memory        `json:"memories"`
	Messages []SourceMessage `json:"messages"`
}

// Query 按多组条件检索，保留首次命中顺序和关联原文，不调用模型。
func Query(ctx context.Context, queries []QueryInput) (QueryResult, error) {
	store.RLock()
	defer store.RUnlock()
	if store.db == nil {
		return QueryResult{}, ErrNotReady
	}
	if err := ctx.Err(); err != nil {
		return QueryResult{}, err
	}
	inputs := make([]QueryInput, len(queries))
	for i, q := range queries {
		q.Subject = strings.TrimSpace(q.Subject)
		q.Relation = strings.TrimSpace(q.Relation)
		q.Object = strings.TrimSpace(q.Object)
		if (q.Subject == "" && q.Object == "") || (q.Subject != "" && q.Object != "" && q.Relation != "") {
			return QueryResult{}, fmt.Errorf("第 %d 组记忆查询需要主语或宾语，最多填写两个字段", i+1)
		}
		inputs[i] = q
	}
	data, err := json.Marshal(inputs)
	if err != nil {
		return QueryResult{}, err
	}
	raw, err := store.db.Query(ctx, string(data))
	if err != nil {
		return QueryResult{}, err
	}

	result := QueryResult{
		Memories: make([]Memory, 0, len(raw.Memories)),
		Messages: make([]SourceMessage, 0, len(raw.Messages)),
	}
	seen := make(map[Memory]struct{}, len(raw.Memories))
	for _, m := range raw.Memories {
		fact := Memory{
			Subject:         string(m.Subject),
			Relation:        string(m.Relation),
			Object:          string(m.Object),
			Weight:          m.Weight,
			Time:            m.Time,
			SourceMessageID: m.SourceMessageID,
		}
		if _, ok := seen[fact]; ok {
			continue
		}
		seen[fact] = struct{}{}
		result.Memories = append(result.Memories, fact)
	}
	for _, msg := range raw.Messages {
		result.Messages = append(result.Messages, SourceMessage{ID: msg.ID, Content: msg.Content})
	}
	return result, nil
}
