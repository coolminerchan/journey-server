package saveimport

import (
	"errors"
	"gucooing/lolo/game/model"
	wire "gucooing/lolo/protocol/proto"
)

func (p *Plan) detail(d *wire.ItemDetail) error {
	if d == nil {
		return nil
	}
	all := append([]*wire.ItemInfo{d.MainItem}, d.TransformedItem...)
	all = append(all, d.Extras...)
	for _, v := range all {
		if v == nil {
			continue
		}
		switch item := v.Item.(type) {
		case *wire.ItemInfo_Weapon:
			if err := p.weapon(item.Weapon, d.PackType); err != nil {
				return err
			}
		case *wire.ItemInfo_Armor:
			if err := p.armor(item.Armor, d.PackType); err != nil {
				return err
			}
		case *wire.ItemInfo_Poster:
			if err := p.poster(item.Poster, d.PackType); err != nil {
				return err
			}
		case *wire.ItemInfo_BaseItem:
			x := item.BaseItem
			if x.ItemId == 0 || x.Num < 0 {
				return errors.New("背包物品数量或编号无效")
			}
			p.Player.Item.GetItemBaseMap()[x.ItemId] = &model.ItemBaseInfo{ItemId: x.ItemId, Num: x.Num, ItemType: v.ItemTag, PackType: d.PackType}
		case *wire.ItemInfo_Outfit:
			x := item.Outfit
			t := &model.ItemFashionInfo{}
			if err := copyFields(t, x); err != nil {
				return err
			}
			t.ItemBaseInfo = &model.ItemBaseInfo{ItemId: x.OutfitId, Num: 1, ItemType: v.ItemTag, PackType: d.PackType}
			t.DyeSchemes = map[uint32]*model.OutfitDyeScheme{}
			for _, scheme := range x.DyeSchemes {
				target := &model.OutfitDyeScheme{}
				if err := copyFields(target, scheme); err != nil {
					return err
				}
				t.DyeSchemes[scheme.SchemeIndex] = target
			}
			p.Player.Item.GetItemFashionMap()[x.OutfitId] = t
		case *wire.ItemInfo_Inscription:
			x := item.Inscription
			t := &model.ItemInscriptionInfo{}
			if err := copyFields(t, x); err != nil {
				return err
			}
			t.ItemBaseInfo = &model.ItemBaseInfo{ItemId: x.InscriptionId, Num: 1, ItemType: v.ItemTag, PackType: d.PackType}
			p.Player.Item.GetItemInscriptionMap()[x.InscriptionId] = t
		case *wire.ItemInfo_Treasure:
			x := item.Treasure
			if x == nil || x.InstanceId == 0 || x.ItemId == 0 || (v.ItemId != 0 && v.ItemId != x.ItemId) {
				return errors.New("藏宝图实例编号无效")
			}
			if p.Player.Item.TreasureMaps == nil {
				p.Player.Item.TreasureMaps = map[uint32]*wire.TreasureInstance{}
			}
			p.Player.Item.TreasureMaps[x.InstanceId] = x
			p.Player.ArchaeologyState().Discovered[x.ItemId] = true
			if e := p.index(x.InstanceId); e != nil {
				return e
			}
		case *wire.ItemInfo_Pet:
			if err := p.pet(item.Pet, d.PackType); err != nil {
				return err
			}
		}
	}
	return nil
}
func (p *Plan) equipped(m *wire.GetAllCharacterEquipRsp) error {
	for _, d := range m.Items {
		if err := p.detail(d); err != nil {
			return err
		}
	}
	return nil
}
func (p *Plan) pets(m *wire.GetPetRsp) error {
	for _, v := range m.Pets {
		if err := p.pet(v, 0); err != nil {
			return err
		}
	}
	return nil
}
func (p *Plan) pet(v *wire.PetInstance, pack wire.PackType) error {
	if v == nil || v.InstanceId == 0 {
		return errors.New("宠物实例编号无效")
	}
	t := &model.ItemPetInfo{}
	if err := copyFields(t, v); err != nil {
		return err
	}
	t.ItemBaseInfo = &model.ItemBaseInfo{ItemId: v.ItemId, Num: 1, ItemType: wire.EBagItemTag_EBagItemTag_Pet, PackType: pack}
	p.Player.Item.GetItemPetInfoMap()[v.InstanceId] = t
	return p.index(v.InstanceId)
}
