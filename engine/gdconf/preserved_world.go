package gdconf

import "path/filepath"

type NebulaArea struct{ ID, SceneID, ItemID, UnlockItemID, UnlockID, RewardQuestID, UnlockCount uint32 }
type NebulaNode struct {
	BoxID, IconID, ItemID         uint32
	ItemCount                     int64
	RelateBoxIDs, UnlockAchieveID []uint32
}
type NebulaBoard struct {
	ID                       uint32
	StoneUnlockDataGroupInfo []NebulaNode
}
type NebulaTask struct{ IndexID, ShowAchieveConditionID, AchieveConditionID uint32 }
type NebulaTasks struct {
	ID                            uint32
	StoneRewardQuestDataGroupInfo []NebulaTask
}
type WorldChallenge struct{ ID, SceneID, StarTimer1, StarTimer2, StarTimer3 uint32 }
type WorldRiddle struct {
	ID                                         uint32
	RewardPoolID, RepeatRewardPoolID           uint32
	NewGainRewardType, NewRepeatGainRewardType int32
}
type PreservedWorldCatalog struct {
	Multiplayer    *MultiplayerCatalog
	Explore        *ExploreCatalog
	ExploreRewards *ExploreRewardCatalog
	Areas          map[uint32]NebulaArea
	Boards         map[uint32]NebulaBoard
	Tasks          map[uint32]NebulaTasks
	Challenges     map[uint32]WorldChallenge
	Riddles        map[uint32]WorldRiddle
}

func LoadPreservedWorld(resource string) (*PreservedWorldCatalog, error) {
	dir := filepath.Join(resource, "Excel")
	c := &PreservedWorldCatalog{}
	a, e := readActivityRows[NebulaArea](dir, "MoonStone", "StoneAreaData")
	if e != nil {
		return nil, e
	}
	c.Areas = indexActivityRows(a, func(v NebulaArea) uint32 { return v.ID })
	b, e := readActivityRows[NebulaBoard](dir, "MoonStone", "StoneUnlockData")
	if e != nil {
		return nil, e
	}
	c.Boards = indexActivityRows(b, func(v NebulaBoard) uint32 { return v.ID })
	t, e := readActivityRows[NebulaTasks](dir, "MoonStone", "StoneRewardQuestData")
	if e != nil {
		return nil, e
	}
	c.Tasks = indexActivityRows(t, func(v NebulaTasks) uint32 { return v.ID })
	ch, e := readActivityRows[WorldChallenge](dir, "Challenge", "Challenge")
	if e != nil {
		return nil, e
	}
	c.Challenges = indexActivityRows(ch, func(v WorldChallenge) uint32 { return v.ID })
	r, e := readActivityRows[WorldRiddle](dir, "Riddle", "Riddle")
	if e != nil {
		return nil, e
	}
	c.Riddles = indexActivityRows(r, func(v WorldRiddle) uint32 { return v.ID })
	c.Explore, e = LoadExploreCatalog(dir)
	if e != nil {
		return nil, e
	}
	c.ExploreRewards, e = LoadExploreRewards(resource, c.Explore)
	if e != nil {
		return nil, e
	}
	c.Multiplayer, e = LoadMultiplayer(resource)
	if e != nil {
		return nil, e
	}
	return c, nil
}
func GetPreservedWorld() *PreservedWorldCatalog {
	if cc == nil {
		return nil
	}
	return cc.PreservedWorld
}
