package agent

import (
	"context"

	"charm.land/fantasy"
	"github.com/chail233/Cith/packages/core-go/internal/model"
)

func NewAgent() (fantasy.Agent, error) {
	chat, err := model.New(context.Background(), "chat")
	if err != nil {
		return nil, err
	}
	return fantasy.NewAgent(chat), nil
}
