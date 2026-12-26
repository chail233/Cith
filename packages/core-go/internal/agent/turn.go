package agent

import (
	"github.com/chail233/Cith/packages/core-go/internal/adapter"
	"github.com/chail233/Cith/packages/core-go/internal/session"
)

type Turn struct {
	adapter.NormalEvent

	Session    *session.Session
	SenderName string
	IsAdmin    bool
}
