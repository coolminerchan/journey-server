package saveimport

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"slices"

	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/game/model"
)

func mapPreserved(expected, actual any) bool {
	a, b := reflect.ValueOf(expected), reflect.ValueOf(actual)
	if a.Kind() != reflect.Map || b.Kind() != reflect.Map {
		return false
	}
	iter := a.MapRange()
	for iter.Next() {
		got := b.MapIndex(iter.Key())
		if !got.IsValid() {
			return false
		}
		wantJSON, _ := json.Marshal(iter.Value().Interface())
		gotJSON, _ := json.Marshal(got.Interface())
		if !bytes.Equal(wantJSON, gotJSON) {
			return false
		}
	}
	return true
}
func verifyNative(p *Plan, native *model.Player) error {
	if len(missingReferences(native)) > 0 {
		return errors.New("导入后存在无法解析的装备引用")
	}
	if native.Item == nil || native.Character == nil || native.Dungeon == nil || native.Scene == nil || native.Progress == nil {
		return errors.New("导入后缺少预期的原生存档模块")
	}
	for _, pair := range [][2]any{{p.Player.Item.ItemWeaponMap, native.Item.ItemWeaponMap}, {p.Player.Item.ItemArmorMap, native.Item.ItemArmorMap}, {p.Player.Item.ItemPosterMap, native.Item.ItemPosterMap}, {p.Player.Item.ItemPetInfoMap, native.Item.ItemPetInfoMap}, {p.Player.Character.CharacterMap, native.Character.CharacterMap}, {p.Player.Item.FurnitureItemMap, native.Item.FurnitureItemMap}} {
		if !mapPreserved(pair[0], pair[1]) {
			return errors.New("导入后的物品、角色或家具实例逐项读回不一致")
		}
	}
	for scene, records := range p.Player.Dungeon.SceneDungeons {
		for id, expected := range records {
			got := native.Dungeon.GetDungeonInScene(scene, id).DungeonData()
			if !pb.Equal(got, expected.DungeonData()) {
				return errors.New("副本快照实际响应读回不一致")
			}
		}
	}
	if p.Player.Progress.Quest != nil && !pb.Equal(p.Player.Progress.Quest, native.Progress.Quest) {
		return errors.New("原任务进度读回不一致")
	}
	if native.Progress.SourceUID != p.UID || native.Progress.SourcePlayerID != p.PlayerID || native.PlayerLabel() != p.UID {
		return errors.New("原账号 UID 或内部 ID 读回不一致")
	}
	for kind, expected := range p.Player.Progress.Life {
		if !pb.Equal(expected, native.GetLifeInfo(expected.LifeBaseInfo.LifeType)) || native.Progress.Life[kind] == nil {
			return errors.New("生活职业等级、技能、成就或领奖记录实际响应读回不一致")
		}
	}
	for kind, expected := range p.Player.Progress.LifeHistory {
		if !pb.Equal(expected, native.Progress.LifeHistory[kind]) {
			return errors.New("生活图鉴历史次数读回不一致")
		}
	}
	if !mapPreserved(p.Player.Progress.Contacts, native.Progress.Contacts) {
		return errors.New("原社交资料逐项读回不一致")
	}
	if !mapPreserved(p.Player.Progress.SocialLists, native.Progress.SocialLists) {
		return errors.New("好友列表分类读回不一致")
	}
	if !mapPreserved(p.Player.Abilities, native.Abilities) {
		return errors.New("能力盘节点等级读回不一致")
	}
	if !pb.Equal(p.Player.Progress.Actions, native.Progress.Actions) {
		return errors.New("动作解锁和已学习状态读回不一致")
	}
	if expected := p.Player.Progress.World; expected != nil {
		actual := native.WorldHistory()
		for _, id := range expected.CollectedIDs {
			if !slices.Contains(actual.CollectedIDs, id) {
				return errors.New("全局收集历史读回缺失")
			}
		}
		if expected.Nebula != nil {
			for _, row := range expected.Nebula.AbilityBadgePages {
				got := native.NebulaPage(row.Page)
				if row.IsReward && !got.IsReward {
					return errors.New("星云树分页领奖状态读回缺失")
				}
				for _, id := range row.ActiveBoxIds {
					if !slices.Contains(got.ActiveBoxIds, id) {
						return errors.New("星云树节点读回缺失")
					}
				}
			}
			for _, id := range expected.Nebula.AbilityBadgeRewardAchieveIds {
				if !slices.Contains(native.NebulaState().AbilityBadgeRewardAchieveIds, id) {
					return errors.New("星云树任务领奖记录读回缺失")
				}
			}
		}
	}
	for id, expected := range p.Player.Character.CharacterMap {
		actual := native.Character.CharacterMap[id].Character()
		if actual.InUseEquipmentPresetIndex != expected.InUseEquipmentPresetIndex || len(actual.EquipmentPresets) != len(expected.EquipmentPresetList) || actual.IsUnlockPayment != expected.IsUnlockPayment {
			return errors.New("角色实际响应预设或布尔值不一致")
		}
	}
	return nil
}

func VerifyDatabase(p *Plan, database string) (any, error) {
	db, err := openDB(database, "ro")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	var userID uint32
	var data []byte
	if err = db.QueryRow("SELECT u.user_id,g.bin_data FROM of_user u JOIN of_game g ON u.user_id=g.user_id WHERE u.sdk_uid=?", p.UID).Scan(&userID, &data); err != nil {
		return nil, err
	}
	raw, err := decompress(data)
	if err != nil {
		return nil, err
	}
	var native model.Player
	if err = json.Unmarshal(raw, &native); err != nil {
		return nil, err
	}
	if err = verifyNative(p, &native); err != nil {
		return nil, err
	}
	for sceneID, expected := range p.Homes {
		var furniture, characters []byte
		if err = db.QueryRow("SELECT garden_furniture_info_map,placed_character_map FROM of_home WHERE user_id=? AND scene_id=?", userID, sceneID).Scan(&furniture, &characters); err != nil {
			return nil, err
		}
		var actual map[int64]*model.FurnitureDetailsInfo
		if err = json.Unmarshal(furniture, &actual); err != nil {
			return nil, err
		}
		if !mapPreserved(expected.GardenFurnitureInfoMap, actual) {
			return nil, errors.New("本人家园布局读回不一致")
		}
	}
	return map[string]any{"uid": p.UID, "target_user_id": userID, "counts": p.Counts, "native_model_verified": true, "native_response_getters_verified": true}, nil
}
