package saveimport

import (
	"gucooing/lolo/game/model"
	wire "gucooing/lolo/protocol/proto"
	"testing"
)

func equippedFixture(a *Archive) *wire.PackNotice {
	a.Main.Characters[0].OutfitPresets = []*wire.OutfitPreset{{Hair: 4011012, Clothes: 4011013, OutfitHideInfo: &wire.OutfitHideInfo{}}}
	clothes := &wire.PackNotice{}
	for _, id := range []uint32{4011012, 4011013} {
		outfit := &wire.Outfit{OutfitId: id, DyeSchemes: []*wire.OutfitDyeScheme{{IsUnLock: true}}}
		clothes.Items = append(clothes.Items, &wire.ItemDetail{MainItem: &wire.ItemInfo{ItemId: id, ItemTag: 21, Item: &wire.ItemInfo_Outfit{Outfit: outfit}}})
	}
	a.Records = append(a.Records, Record{Source: "wardrobe", Message: clothes})
	return clothes
}

func TestWornOutfitReferences(t *testing.T) {
	main := &wire.PlayerMainDataRsp{
		Status: 1, PlayerLabel: 70001, PlayerId: 80002, PlayerName: "restored", Level: 9,
		QuestDetail: &wire.QuestDetail{}, Team: &wire.Team{Char1: 101001},
		Characters: []*wire.Character{{CharacterId: 101001, Level: 5}},
	}
	a := &Archive{UID: 70001, PlayerID: 80002, Main: main, Digest: "fixture"}
	before, err := Convert(a)
	if err != nil || len(before.Blockers) == 0 {
		t.Fatal("missing active look")
	}
	equippedFixture(a)
	p, err := Convert(a)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Blockers) != 0 {
		t.Fatal("valid outfit", p.Blockers)
	}
	explorer := p.Player.Character.CharacterMap[101001]
	worn := explorer.OutfitPresetList[0]
	check := func(want bool) {
		t.Helper()
		missing := map[string]bool{}
		checkWornOutfit(p.Player, explorer, missing)
		if (len(missing) > 0) != want {
			t.Fatal("outfit validation", want, missing)
		}
	}
	check(false)
	worn.Hat = 4011011
	check(true)
	p.Player.Item.ItemFashionMap[4011011] = &model.ItemFashionInfo{OutfitId: 4011012}
	check(true)
	p.Player.Item.ItemFashionMap[4011011].OutfitId = 4011011
	check(false)
	worn.Hair = 0
	check(true)
	worn.Hair = 4011012
	worn.Clothes = 0
	check(true)
	worn.Clothes = 4011013
	check(false)
	delete(p.Player.Item.ItemFashionMap, 4011013)
	check(true)
}
