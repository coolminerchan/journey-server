package config

import (
	"github.com/gookit/slog"
)

type Game struct {
	SupplyBox      *SupplyBoxRules    `json:"SupplyBox,omitempty"`
	Fireworks      *FireworksSchedule `json:"Fireworks,omitempty"`
	AllAccountOpen *bool              `json:"AllAccountOpen,omitempty"`
	EntranceMode   string             `json:"EntranceMode"`
	Log            *Log               `json:"Log"`
	MsgChanSize    int                `json:"MsgChanSize"`
	BotList        []*Bot             `json:"BotList"`
}

// The preserved client contains the refill interval, but no server-side reward
// table. Keep this local preservation reward explicit and configurable.
type SupplyBoxRules struct {
	Enabled       *bool                   `json:"Enabled,omitempty"`
	Rewards       []SupplyBoxReward       `json:"Rewards,omitempty"`
	RandomRewards []SupplyBoxRandomReward `json:"RandomRewards,omitempty"`
}

type SupplyBoxRandomReward struct {
	ItemIDs  []uint32 `json:"ItemIDs"`
	MinCount int64    `json:"MinCount"`
	MaxCount int64    `json:"MaxCount"`
}
type SupplyBoxReward struct {
	ItemID uint32 `json:"ItemID"`
	Count  int64  `json:"Count"`
}

type FireworksSchedule struct {
	Enabled        *bool  `json:"Enabled,omitempty"`
	Hours          []int  `json:"Hours,omitempty"`
	SceneID        uint32 `json:"SceneID,omitempty"`
	FireworksID    uint32 `json:"FireworksID,omitempty"`
	NightStartHour int    `json:"NightStartHour,omitempty"`
	NightEndHour   int    `json:"NightEndHour,omitempty"`
}

// Preservation test servers open actions and content for every account by
// default. An administrator can explicitly restore the old entrance policy.
func (x *Game) OpenAllAccounts() bool { return x.AllAccountOpen == nil || *x.AllAccountOpen }

var defaultGame = &Game{
	EntranceMode: "original",
	Log: &Log{
		Level:   slog.InfoLevel,
		LogFile: false,
		AppName: "Game",
	},
	MsgChanSize: 100,
	BotList:     make([]*Bot, 0),
}

func GetGame() *Game {
	if GetConfig().Game == nil {
		GetConfig().Game = defaultGame
	}
	return GetConfig().Game
}

func (x *Game) GetLog() *Log {
	return x.Log
}

func (x *Game) GetMsgChanSize() int {
	return x.MsgChanSize
}

func (x *Game) GetBotList() []*Bot {
	return x.BotList
}
