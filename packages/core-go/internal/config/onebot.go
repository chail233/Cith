package config

import (
	"fmt"
	"slices"
)

const (
	defaultOnebotPort          = 2365
	defaultTargetGroupID       = "your_group_id"
	defaultTargetUserID        = "your_user_id"
	defaultEnableProactiveChat = true
	defaultProactiveChatLimit  = 20
)

type OneBotConfig struct {
	WSPort              int               `json:"wsPort"`
	Token               string            `json:"token"`
	TargetGroupID       []string          `json:"targetGroupId"`
	TargetUserID        []string          `json:"targetUserId"`
	Owner               []string          `json:"owner"`
	Members             map[string]string `json:"members"`
	EnableProactiveChat bool              `json:"enableProactiveChat"`
	ProactiveChatLimit  int               `json:"proactiveChatLimit"`
}

func defaultOneBotConfig() OneBotConfig {
	return OneBotConfig{
		WSPort:              defaultOnebotPort,
		TargetGroupID:       []string{defaultTargetGroupID},
		TargetUserID:        []string{defaultTargetUserID},
		Members:             make(map[string]string),
		EnableProactiveChat: defaultEnableProactiveChat,
		ProactiveChatLimit:  defaultProactiveChatLimit,
	}
}

func (cfg *OneBotConfig) validate() error {
	if !slices.ContainsFunc(cfg.Owner, configured) {
		return fmt.Errorf("onebot.owner 至少需要一个有效的管理员 ID")
	}
	if cfg.TargetGroupID == nil || cfg.TargetUserID == nil {
		return fmt.Errorf("onebot.targetGroupId 和 onebot.targetUserId 必须是数组，不能为 null")
	}
	if len(cfg.TargetGroupID) > 0 && len(cfg.TargetUserID) > 0 &&
		!slices.ContainsFunc(cfg.TargetGroupID, configured) && !slices.ContainsFunc(cfg.TargetUserID, configured) {
		return fmt.Errorf("onebot.targetGroupId 或 onebot.targetUserId 至少配置一个有效 ID，空数组表示全放行")
	}
	if cfg.WSPort < 1 || cfg.WSPort > 65535 {
		return fmt.Errorf("onebot.wsPort 必须在 1 到 65535 之间")
	}
	return nil
}

func (cfg *OneBotConfig) IsTarget(from, id string) bool {
	switch from {
	case "user":
		return len(cfg.TargetUserID) == 0 || slices.Contains(cfg.TargetUserID, id)
	case "group":
		return len(cfg.TargetGroupID) == 0 || slices.Contains(cfg.TargetGroupID, id)
	}
	return false
}
