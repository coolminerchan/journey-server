package game

import (
	"fmt"
	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"math/rand/v2"
)

// Coins settle directly in the permanent inventory. Equipment and all other
// configured drop types retain the existing pickup / temporary-bag route.
func splitMonsterCoins(stacks []model.LifeBalance) (coins, ground []model.LifeBalance) {
	for _, value := range stacks {
		if value.ID == 101 && value.Tag == proto.EBagItemTag_EBagItemTag_Currency {
			coins = append(coins, value)
		} else {
			ground = append(ground, value)
		}
	}
	return coins, ground
}

func monsterGroundDrop(drop *model.DungeonDrop) *proto.DropItem {
	if drop == nil || len(drop.Stacks)+len(drop.Gear()) == 0 {
		return nil
	}
	return &proto.DropItem{Index: drop.Index, Items: drop.Items(proto.PackType_PackType_TempStorageArea)}
}

// Index0 is the real client's default, not a spawn identity. Nonzero RPC
// packet IDs deduplicate that event within its scene/run. When an old one-way
// request has no packet ID, separate arrivals cannot be safely conflated by
// monster ID/time; the bounded local nonce preserves distinct kills. This is
// not a claim of authoritative spawn validation or complete anti-cheat.
func zeroMonsterEvent(packet []uint64, nonce *uint32, session string, scope *string, epoch *uint32) string {
	if *epoch == 0 || *scope != session {
		*epoch++
		*scope = session
	}
	if len(packet) > 0 && packet[0] > 0 {
		return fmt.Sprintf("%d/p%d", *epoch, packet[0])
	}
	if len(packet) > 1 && packet[1] > 0 {
		return fmt.Sprintf("%d/n%d", *epoch, packet[1])
	}
	*nonce++
	return fmt.Sprintf("%d/f%d", *epoch, *nonce)
}

func equipmentRewardPlayerLevel(s *model.Player) (uint32, error) {
	if basic, ok := db.GetGameBasic(s.UserId); ok && basic != nil {
		return s.CurrentLevel(basic.Level), nil
	}
	return 0, fmt.Errorf("local equipment reward player level unavailable")
}

func (g *Game) monsterRewards(s *model.Player, id uint32, tag int32, dungeon bool) ([]model.LifeBalance, []model.EBagItemTag, error) {
	if cfg := gdconf.GetMonsterCharacterConfigure(id); cfg != nil && cfg.RewardPoolID > 0 {
		basic, ok := db.GetGameBasic(s.UserId)
		if !ok {
			return nil, nil, fmt.Errorf("monster reward player level unavailable")
		}
		specs, ok := rewardPoolSpecs(uint32(cfg.RewardPoolID), s.CurrentLevel(basic.Level))
		if !ok {
			return nil, nil, fmt.Errorf("monster %d explicit reward pool %d unsupported", id, cfg.RewardPoolID)
		}
		return model.PrepareGameplayItems(specs, rand.Int64N)
	}
	if dungeon {
		level, err := equipmentRewardPlayerLevel(s)
		if err != nil {
			return nil, nil, err
		}
		return localDungeonLoot(tag, s.GetSceneModel().GetWorldLevel(), level)
	}
	return worldLoot(s, tag)
}
