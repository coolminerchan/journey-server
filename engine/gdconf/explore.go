package gdconf

type ExploreItem struct{ RewarItemID uint32 }
type ExploreDefinition struct {
	ID                                     uint32
	NeedTime                               int64
	QuickNeedItem                          uint32
	QuickNeedItemCount                     int64
	NeedSceneID, NeedPlayerLevel, NeedItem uint32
	NeedItemCount                          int64
	ExploreAreaItem                        []ExploreItem
	NewExploreDifficulty                   int32
	StartTime, EndTime                     string
	MaxTimes                               uint32
	SpecialRewardItemID                    uint32
	ExploreActivityItem                    []ExploreItem
}
type ExploreIntervalDefinition struct {
	ID                        uint32
	RetentionTime, Time       int64
	NeedItemID                uint32
	CaptainCount, MemberCount int64
	QuickNeedItem             uint32
	QuickNeedItemCount        int64
}
type ExploreCatalog struct {
	Areas, Activities map[uint32]ExploreDefinition
	Intervals         map[uint32]ExploreIntervalDefinition
}

func LoadExploreCatalog(dir string) (*ExploreCatalog, error) {
	areas, e := readActivityRows[ExploreDefinition](dir, "Explore", "ExploreArea")
	if e != nil {
		return nil, e
	}
	acts, e := readActivityRows[ExploreDefinition](dir, "Explore", "ExploreActivity")
	if e != nil {
		return nil, e
	}
	intervals, e := readActivityRows[ExploreIntervalDefinition](dir, "Explore", "ExploreInterval")
	if e != nil {
		return nil, e
	}
	return &ExploreCatalog{indexActivityRows(areas, func(v ExploreDefinition) uint32 { return v.ID }), indexActivityRows(acts, func(v ExploreDefinition) uint32 { return v.ID }), indexActivityRows(intervals, func(v ExploreIntervalDefinition) uint32 { return v.ID })}, nil
}
func GetExploreCatalog() *ExploreCatalog {
	if cc == nil || cc.PreservedWorld == nil {
		return nil
	}
	return cc.PreservedWorld.Explore
}
