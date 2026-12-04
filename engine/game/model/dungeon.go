package model

import (
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/protocol/proto"
)

type DungeonModel struct {
	SweepMultiple map[uint32]uint32                  `json:"sweepMultiple,omitempty"`
	DungeonMap    map[uint32]*DungeonInfo            // 副本存档数据
	SceneDungeons map[uint32]map[uint32]*DungeonInfo `json:"sceneDungeons,omitempty"`
}

func (s *Player) GetDungeonModel() *DungeonModel {
	if s.Dungeon == nil {
		s.Dungeon = new(DungeonModel)
	}
	return s.Dungeon
}

func (m *DungeonModel) GetDungeonMap() map[uint32]*DungeonInfo {
	if m.DungeonMap == nil {
		m.DungeonMap = make(map[uint32]*DungeonInfo)
	}
	return m.DungeonMap
}

func (m *DungeonModel) GetDungeonInfo(dungeonId uint32) *DungeonInfo {
	list := m.GetDungeonMap()
	info, ok := list[dungeonId]
	if !ok {
		info = &DungeonInfo{
			DungeonID: dungeonId,
		}
		list[dungeonId] = info
	}
	return info
}

// LookupDungeonInScene reads a scoped record without creating save data.
func (m *DungeonModel) LookupDungeonInScene(sceneID, dungeonID uint32) *DungeonInfo {
	if m == nil {
		return nil
	}
	if records := m.SceneDungeons[sceneID]; records != nil {
		if v := records[dungeonID]; v != nil {
			return v
		}
	}
	// A snapshot for another overworld must not become proof of a clear here.
	for other, records := range m.SceneDungeons {
		if other != sceneID && records[dungeonID] != nil {
			return &DungeonInfo{DungeonID: dungeonID}
		}
	}
	return m.DungeonMap[dungeonID]
}

func (m *DungeonModel) GetDungeonInScene(sceneID, dungeonID uint32) *DungeonInfo {
	if existing := m.LookupDungeonInScene(sceneID, dungeonID); existing != nil {
		return existing
	}
	return m.GetDungeonInfo(dungeonID)
}

// 副本数据
type DungeonInfo struct {
	ObjectiveCounts        map[uint32]uint64       `json:"objective_counts,omitempty"`
	ObjectiveBoxes         map[uint32]bool         `json:"objective_boxes,omitempty"`
	RunStartedAt           int64                   `json:"-"`
	RunEnded               bool                    `json:"-"`
	LastRunDurationSeconds int64                   `json:"last_run_duration_seconds,omitempty"`
	EnterTimes             uint32                  `json:"enter_times,omitempty"`
	ExitTimes              uint32                  `json:"exit_times,omitempty"`
	FinishTimes            uint32                  `json:"finish_times,omitempty"`
	Coins                  []uint32                `json:"coins,omitempty"`
	TaskFinishReward       proto.RewardStatus      `json:"task_finish_reward,omitempty"`
	StarReward             proto.RewardStatus      `json:"star_reward,omitempty"`
	Monsters               []uint32                `json:"monsters,omitempty"`
	IsOpenSecretBox        bool                    `json:"is_open_secret_box,omitempty"`
	DungeonID              uint32                  `json:"dungeon_id"`        // 副本id
	TeamInfo               TeamInfo                `json:"team_info"`         // 队伍信息
	AllTaskFinished        bool                    `json:"all_task_finished"` // 是否完成全部任务
	LastEnterTime          int64                   `json:"last_enter_time"`   // 上次进入时间
	LastFinishTime         int64                   `json:"last_finish_time"`  // 上次完成时间
	Pos                    *proto.Vector3          `json:"pos"`
	Rot                    *proto.Vector3          `json:"rot"`
	TreasureBoxes          map[uint32]*TreasureBox `json:"treasure_boxes"` // 宝箱状态
}

func (d *DungeonInfo) GetTreasureBoxes() map[uint32]*TreasureBox {
	if d.TreasureBoxes == nil {
		d.TreasureBoxes = make(map[uint32]*TreasureBox)
		conf := gdconf.GetDungeonSceneInfo(d.DungeonID)
		if conf == nil {
			log.Game.Warnf("[DungeonID:%d]未找到有效的副本场景配置", d.DungeonID)
			return d.TreasureBoxes
		}
		for _, cti := range conf.Info.GetCollectionTreasureInfos() {
			info := &TreasureBox{
				Index:           uint32(cti.Index),
				BoxId:           uint32(cti.ID),
				Type:            0,
				State:           proto.TreasureBoxState_TreasureBoxState_Close,
				NextRefreshTime: 0,
			}
			tbc := gdconf.GetTreasureBoxConfigure(info.BoxId)
			if tbc != nil {
				info.Type = proto.ETreasureBoxType(tbc.NewTreasureBoxType)
			}
			d.TreasureBoxes[uint32(cti.ID)] = info
		}
	}
	return d.TreasureBoxes
}

func (d *DungeonInfo) DungeonData() *proto.DungeonData {
	info := &proto.DungeonData{
		DungeonId:        d.DungeonID,
		AllTaskFinished:  d.AllTaskFinished,
		EnterTimes:       d.EnterTimes,
		ExitTimes:        d.ExitTimes,
		FinishTimes:      d.FinishTimes,
		Coins:            append([]uint32{}, d.Coins...),
		LastFinishTime:   d.LastFinishTime, // 上次完成时间
		TaskFinishReward: d.TaskFinishReward,
		StarReward:       d.StarReward,
		Monsters:         append([]uint32{}, d.Monsters...),
		Char1:            d.TeamInfo.Char1,
		Char2:            d.TeamInfo.Char2,
		Char3:            d.TeamInfo.Char3,
		LastEnterTime:    d.LastEnterTime, // 上次进入时间
		Pos:              d.Pos,
		Rot:              d.Rot,
		IsOpenSecretBox:  d.IsOpenSecretBox,
	}

	return info
}

type SceneDungeon struct {
	*ScenePlayerInfo
	Info *DungeonInfo
}
