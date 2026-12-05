package game

import (
	"sort"
	"time"

	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
)

// The client runs a bag-change/red-dot update per row on its window thread.
// After the first successful scene record, the existing world timer sends a
// page at a time. A responsive scene record or heartbeat renews a bounded
// window, so an unresponsive client cannot accumulate the entire inventory.
const loginInventorySmall = 128
const loginInventoryBatch = 32
const loginInventoryWindow = 32
const loginInventoryInterval = 100 * time.Millisecond

type loginItemKind uint8

const (
	loginBase loginItemKind = iota + 1
	loginOutfit
	loginWeapon
	loginArmor
	loginPoster
)

type loginItemKey struct {
	kind loginItemKind
	id   uint32
}

type loginInventory struct {
	session    string
	sceneReady bool
	pagesLeft  int
	nextAt     time.Time
	order      []loginItemKey
	pending    map[loginItemKey]bool
}

func loginKey(detail *proto.ItemDetail) loginItemKey {
	if detail.GetPackType() != proto.PackType_PackType_Inventory {
		return loginItemKey{}
	}
	item := detail.GetMainItem()
	switch row := item.GetItem().(type) {
	case *proto.ItemInfo_BaseItem:
		return loginItemKey{loginBase, item.GetItemId()}
	case *proto.ItemInfo_Outfit:
		return loginItemKey{loginOutfit, row.Outfit.GetOutfitId()}
	case *proto.ItemInfo_Weapon:
		return loginItemKey{loginWeapon, row.Weapon.GetInstanceId()}
	case *proto.ItemInfo_Armor:
		return loginItemKey{loginArmor, row.Armor.GetInstanceId()}
	case *proto.ItemInfo_Poster:
		return loginItemKey{loginPoster, row.Poster.GetInstanceId()}
	}
	return loginItemKey{}
}

// Keep keys rather than snapshot rows. A transaction may replace the entire
// ItemModel while the client is rendering; only current holdings may be sent.
func (k loginItemKey) current(i *model.ItemModel) model.EBagItemTag {
	switch k.kind {
	case loginBase:
		if v := i.ItemBaseInfo[k.id]; v != nil {
			return v
		}
	case loginOutfit:
		if v := i.ItemFashionMap[k.id]; v != nil {
			return v
		}
	case loginWeapon:
		if v := i.ItemWeaponMap[k.id]; v != nil {
			return v
		}
	case loginArmor:
		if v := i.ItemArmorMap[k.id]; v != nil {
			return v
		}
	case loginPoster:
		if v := i.ItemPosterMap[k.id]; v != nil {
			return v
		}
	}
	return nil
}

// Legacy saves can reference an equipped item from a character's current
// preset even when its reciprocal wearer field is unset.
func loginEquipped(s *model.Player) map[loginItemKey]bool {
	keep := make(map[loginItemKey]bool)
	if s.Character == nil {
		return keep
	}
	for _, c := range s.Character.CharacterMap {
		if c == nil {
			continue
		}
		keep[loginItemKey{loginWeapon, c.GatherWeapon}] = true
		keep[loginItemKey{loginWeapon, c.MpGameWeapon}] = true
		if slots := c.EquipmentPresetList[c.InUseEquipmentPresetIndex]; slots != nil {
			keep[loginItemKey{loginWeapon, slots.WeaponInstanceId}] = true
			for _, piece := range slots.Armors {
				if piece != nil {
					keep[loginItemKey{loginArmor, piece.InstanceId}] = true
				}
			}
			for _, poster := range slots.Posters {
				if poster != nil {
					keep[loginItemKey{loginPoster, poster.InstanceId}] = true
				}
			}
		}
		if v := c.OutfitPresetList[c.InUseOutfitPresetIndex]; v != nil {
			for _, id := range []uint32{v.Hat, v.Hair, v.Clothes, v.Ornament, v.PendTop, v.PendChest,
				v.PendPelvis, v.PendUpFace, v.PendDownFace, v.PendLeftHand, v.PendRightHand, v.PendLeftFoot, v.PendRightFoot} {
				keep[loginItemKey{loginOutfit, id}] = true
			}
		}
	}
	return keep
}

func loginImmediateItem(item *proto.ItemInfo) bool {
	switch item.GetItemTag() {
	case proto.EBagItemTag_EBagItemTag_Currency, proto.EBagItemTag_EBagItemTag_MoonStone,
		proto.EBagItemTag_EBagItemTag_Energy, proto.EBagItemTag_EBagItemTag_Vitality,
		proto.EBagItemTag_EBagItemTag_PlayerExp, proto.EBagItemTag_EBagItemTag_WorldLevel,
		proto.EBagItemTag_EBagItemTag_Material, proto.EBagItemTag_EBagItemTag_Quest,
		proto.EBagItemTag_EBagItemTag_Food, proto.EBagItemTag_EBagItemTag_Fish,
		proto.EBagItemTag_EBagItemTag_Baitbox, proto.EBagItemTag_EBagItemTag_Agentia,
		proto.EBagItemTag_EBagItemTag_StrengthStone, proto.EBagItemTag_EBagItemTag_ExpBook:
		return true
	}
	return false
}

func (g *Game) prepareLoginInventory(s *model.Player, notice *proto.PackNotice, equipped map[loginItemKey]bool) {
	delete(g.loginInventories, s)
	if len(notice.Items) <= loginInventorySmall {
		return
	}
	state := &loginInventory{session: s.LoginUUID, pending: make(map[loginItemKey]bool)}
	// Sewing checks the actual outfit in the bag when it first builds its
	// recipe list. Prioritise owned turntable products used as their own
	// formula. A displayed prize pool by itself never creates inventory.
	recipeOutfits := make(map[uint32]bool)
	catalog, sewing := gdconf.GetActivityCatalog(), gdconf.GetLifeConfig(proto.LifeType_LifeType_Sewing)
	if catalog != nil && sewing != nil {
		for _, pool := range catalog.TurntablePools {
			for _, slot := range pool.TurntablePoolItem {
				r := sewing.Recipes[slot.ItemID]
				if r != nil && r.NeedFormulaItemID == slot.ItemID && r.GetItemID == slot.ItemID {
					recipeOutfits[slot.ItemID] = true
				}
			}
		}
	}
	first := make([]*proto.ItemDetail, 0, loginInventorySmall)
	seen := make(map[loginItemKey]bool)
	var collections []loginItemKey
	for _, row := range notice.Items {
		k := loginKey(row)
		if k.id != 0 {
			// Preserve the original full notice for ambiguous legacy identities.
			if seen[k] {
				return
			}
			seen[k] = true
		}
		item := row.GetMainItem()
		if k.id == 0 || equipped[k] || loginImmediateItem(item) || (k.kind == loginOutfit && (recipeOutfits[k.id] || gdconf.OriginalUnavailableOutfit(k.id))) ||
			item.GetWeapon().GetWearerId() != 0 || item.GetArmor().GetWearerId() != 0 || item.GetPoster().GetWearerId() != 0 ||
			k.current(s.Item) == nil {
			first = append(first, row)
			continue
		}
		state.pending[k] = true
		if item.GetItemTag() == proto.EBagItemTag_EBagItemTag_Collection {
			collections = append(collections, k)
		} else {
			state.order = append(state.order, k)
		}
	}
	// Ordinary usable items arrive before bulk collection records. Stable order
	// also makes entering the same save twice independent of Go map iteration.
	for _, group := range [][]loginItemKey{state.order, collections} {
		sort.Slice(group, func(i, j int) bool {
			if group[i].kind == group[j].kind {
				return group[i].id < group[j].id
			}
			return group[i].kind < group[j].kind
		})
	}
	state.order = append(state.order, collections...)
	if len(state.order) == 0 {
		return
	}
	if g.loginInventories == nil {
		g.loginInventories = make(map[*model.Player]*loginInventory)
	}
	g.loginInventories[s] = state
	notice.Items = first
}

func (g *Game) advanceLoginInventory(s *model.Player, sceneRecord bool, now time.Time) {
	state := g.loginInventories[s]
	if state == nil || s.LoginUUID != state.session || !s.Online || s.NetFreeze {
		return
	}
	if !sceneRecord && !state.sceneReady {
		return
	}
	state.sceneReady = true
	state.pagesLeft = loginInventoryWindow
	g.sendLoginInventoryPage(s, state, now)
}

// Runs on the game loop. A delayed server tick cannot send a burst of pages.
func (g *Game) tickLoginInventories(now time.Time) {
	for player, state := range g.loginInventories {
		if state.session != player.LoginUUID || !player.Online {
			delete(g.loginInventories, player)
			continue
		}
		if state.sceneReady && !player.NetFreeze {
			g.sendLoginInventoryPage(player, state, now)
		}
	}
}

func (g *Game) sendLoginInventoryPage(s *model.Player, state *loginInventory, now time.Time) {
	if state.pagesLeft == 0 || now.Before(state.nextAt) {
		return
	}
	state.nextAt = now.Add(loginInventoryInterval)
	state.pagesLeft--
	items := make([]*proto.ItemDetail, 0, loginInventoryBatch)
	for len(state.order) != 0 && len(items) < loginInventoryBatch {
		k := state.order[0]
		state.order = state.order[1:]
		if !state.pending[k] {
			continue
		}
		delete(state.pending, k)
		if item := k.current(s.GetItemModel()); item != nil {
			items = append(items, item.ItemDetail())
		}
	}
	if len(state.order) == 0 {
		delete(g.loginInventories, s)
	}
	if len(items) != 0 {
		g.send(s, 0, &proto.PackNotice{Status: proto.StatusCode_StatusCode_Ok, Items: items})
	}
}

// Send remaining owned prerequisite items before the sewing catalogue response.
func (g *Game) sendSewingPrerequisites(s *model.Player) {
	state := g.loginInventories[s]
	if state == nil || state.session != s.LoginUUID {
		return
	}
	cfg := gdconf.GetLifeConfig(proto.LifeType_LifeType_Sewing)
	if cfg == nil {
		return
	}
	items := []*proto.ItemDetail{}
	for _, r := range cfg.Recipes {
		if !r.IsShow {
			continue
		}
		for _, id := range []uint32{r.NeedFormulaItemID, r.NeedShowbookItemID} {
			if id == 0 {
				continue
			}
			for _, kind := range []loginItemKind{loginBase, loginOutfit} {
				key := loginItemKey{kind, id}
				if state.pending[key] {
					if row := key.current(s.Item); row != nil {
						items = append(items, row.ItemDetail())
						delete(state.pending, key)
					}
				}
			}
		}
	}
	if len(items) > 0 {
		g.send(s, 0, &proto.PackNotice{Status: proto.StatusCode_StatusCode_Ok, Items: items})
	}
}
