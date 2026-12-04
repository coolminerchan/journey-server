package activitydata

type ActivityReward struct {
	ItemID  uint32
	ItemNum int64
}
type SandbagSlot struct{ Index, RewardPoolGroupID, OutputCeiling, ResetType uint32 }
type SandbagDefinition struct {
	ID, ObjectID            uint32
	ActivityInteractionItem []SandbagSlot
	Tiers                   map[uint32]SandbagTier
}
type SandbagTier struct {
	Index                        uint32
	CompletionCount              int64
	FullServerActivityRewardItem []ActivityReward
}
