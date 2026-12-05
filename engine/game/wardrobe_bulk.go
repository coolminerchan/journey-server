package game

import (
	"time"

	"gucooing/lolo/db"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/protocol/proto"
)

// Never open or replace an offline save. Deliver against the live player on
// the game loop after login. If the process stops before deleting the queue
// row, the next plan skips all previously committed items.
func (b *mailAdminBridge) deliverWardrobes(now time.Time) {
	if now.Before(b.wardrobeRetryAt) {
		return
	}
	if b.wardrobeReload.Swap(false) || b.pendingWardrobe == nil {
		ids, err := db.PendingWardrobePlayers()
		if err != nil {
			b.wardrobeReload.Store(true)
			b.wardrobeRetryAt = now.Add(10 * time.Second)
			log.Game.Warnf("服饰补领队列暂不可读: %v", err)
			return
		}
		b.pendingWardrobe = make(map[uint32]time.Time, len(ids))
		for _, id := range ids {
			b.pendingWardrobe[id] = time.Time{}
		}
	}
	if len(b.pendingWardrobe) == 0 {
		return
	}
	for id, p := range b.game.userMap {
		retryAt, pending := b.pendingWardrobe[id]
		if !pending || now.Before(retryAt) || !p.Online || p.NetFreeze {
			continue
		}
		plan, err := b.game.applyWardrobe(p, true, nil)
		if err == nil {
			// Retry a missing client notification even if the item was already
			// committed. A resync does not earn any additional dye slots.
			added := make(map[uint32]bool, len(plan.Missing))
			for _, outfit := range plan.Missing {
				added[outfit] = true
			}
			var synced []*proto.ItemDetail
			for _, entry := range gdconf.GetWardrobeCatalog().Entries {
				if !entry.AssetPresent || entry.Disabled || entry.Sold || added[entry.ID] {
					continue
				}
				if stock := p.GetItemModel().GetItemFashionInfo(entry.ID); stock != nil {
					synced = append(synced, stock.ItemDetail())
				}
			}
			if len(synced) > 0 {
				b.game.PackNoticeByItems(p, synced)
			}
			err = db.FinishWardrobeGrant(id)
		}
		if err != nil {
			b.pendingWardrobe[id] = now.Add(time.Minute)
			log.Game.Warnf("玩家 %d 衣橱补领稍后重试: %v", id, err)
		} else {
			delete(b.pendingWardrobe, id)
		}
		// Bound the inventory snapshot cost in any one gameplay tick.
		return
	}
}
