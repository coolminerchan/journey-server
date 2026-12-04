package saveimport

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strings"

	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	wire "gucooing/lolo/protocol/proto"
)

type Plan struct {
	operation              *importOperation
	blessingEvidence       map[uint32][]uint32
	ManualAbyss            *model.ManualAbyssCorrection      `json:"manual_abyss_correction,omitempty"`
	ProgressOnly           bool                              `json:"progress_evidence_only,omitempty"`
	BlessingTreeOnly       bool                              `json:"blessing_tree_evidence_only,omitempty"`
	ShopHistoryOnly        bool                              `json:"shop_history_evidence_only,omitempty"`
	WorldLevelManual       *model.WorldLevelCorrection       `json:"manual_world_level_correction,omitempty"`
	WorldLevelOnly         bool                              `json:"world_level_evidence_only,omitempty"`
	Kind                   string                            `json:"kind,omitempty"`
	SceneProcessesObserved bool                              `json:"-"`
	Blockers               []string                          `json:"blockers"`
	HomePreferences        *wire.GardenBaseInfo              `json:"-"`
	SourcePath             string                            `json:"-"`
	UID                    uint32                            `json:"uid"`
	PlayerID               uint32                            `json:"player_id"`
	Name                   string                            `json:"name"`
	SHA256                 string                            `json:"sha256"`
	Player                 *model.Player                     `json:"-"`
	Basic                  *db.OFGameBasic                   `json:"-"`
	Homes                  map[uint32]*model.SceneGardenData `json:"-"`
	Counts                 map[string]int                    `json:"counts"`
	Warnings               []string                          `json:"warnings"`
	SnapshotPolicy         string                            `json:"snapshot_policy"`
	DungeonConflicts       []uint32                          `json:"dungeon_conflicts"`
	Sources                map[string][]string               `json:"-"`
	Items                  map[string]map[uint32]bool        `json:"-"`
}

func normalized(s string) string { return strings.ToLower(strings.ReplaceAll(s, "_", "")) }

// Copy same-named fields with strict native types. Source identifiers that differ
// by meaning (item ID, instance ID, UID) are assigned explicitly by converters.
func matching(dst, src reflect.Value) error {
	for src.Kind() == reflect.Pointer {
		if src.IsNil() {
			return nil
		}
		src = src.Elem()
	}
	if dst.Kind() == reflect.Pointer {
		if dst.IsNil() {
			dst.Set(reflect.New(dst.Type().Elem()))
		}
		return matching(dst.Elem(), src)
	}
	switch dst.Kind() {
	case reflect.Struct:
		if src.Kind() != reflect.Struct {
			return fmt.Errorf("字段类型不兼容 %s", dst.Type())
		}
		fields := map[string]reflect.Value{}
		st := src.Type()
		for i := 0; i < src.NumField(); i++ {
			if st.Field(i).PkgPath == "" {
				fields[normalized(st.Field(i).Name)] = src.Field(i)
			}
		}
		dt := dst.Type()
		for i := 0; i < dst.NumField(); i++ {
			f := dt.Field(i)
			if f.PkgPath != "" || f.Tag.Get("json") == "-" {
				continue
			}
			if f.Anonymous {
				if err := matching(dst.Field(i), src); err != nil {
					return err
				}
				continue
			}
			if value, ok := fields[normalized(f.Name)]; ok {
				if err := matching(dst.Field(i), value); err != nil {
					return err
				}
			}
		}
	case reflect.Slice:
		if src.Kind() != reflect.Slice {
			return fmt.Errorf("列表字段类型不兼容 %s", dst.Type())
		}
		out := reflect.MakeSlice(dst.Type(), src.Len(), src.Len())
		for i := 0; i < src.Len(); i++ {
			if err := matching(out.Index(i), src.Index(i)); err != nil {
				return err
			}
		}
		dst.Set(out)
	case reflect.Map:
		if src.Kind() == reflect.Slice {
			return nil
		}
		if src.Kind() != reflect.Map {
			return fmt.Errorf("映射字段类型不兼容 %s", dst.Type())
		}
		out := reflect.MakeMap(dst.Type())
		iter := src.MapRange()
		for iter.Next() {
			k, v := reflect.New(dst.Type().Key()).Elem(), reflect.New(dst.Type().Elem()).Elem()
			if err := matching(k, iter.Key()); err != nil {
				return err
			}
			if err := matching(v, iter.Value()); err != nil {
				return err
			}
			out.SetMapIndex(k, v)
		}
		dst.Set(out)
	case reflect.Bool:
		if src.Kind() != reflect.Bool {
			return errors.New("布尔字段不能转换为数字")
		}
		dst.SetBool(src.Bool())
	case reflect.String:
		if src.Kind() != reflect.String {
			return errors.New("字符串字段类型无效")
		}
		dst.SetString(src.String())
	case reflect.Uint, reflect.Uint32, reflect.Uint64:
		var n uint64
		switch src.Kind() {
		case reflect.Uint, reflect.Uint32, reflect.Uint64:
			n = src.Uint()
		case reflect.Int, reflect.Int32, reflect.Int64:
			if src.Int() < 0 {
				return errors.New("负数不能写入无符号字段")
			}
			n = uint64(src.Int())
		default:
			return errors.New("整数类型无效")
		}
		if dst.OverflowUint(n) {
			return errors.New("整数超出存档范围")
		}
		dst.SetUint(n)
	case reflect.Int, reflect.Int32, reflect.Int64:
		var n int64
		switch src.Kind() {
		case reflect.Uint, reflect.Uint32, reflect.Uint64:
			if src.Uint() > math.MaxInt64 {
				return errors.New("整数超出存档范围")
			}
			n = int64(src.Uint())
		case reflect.Int, reflect.Int32, reflect.Int64:
			n = src.Int()
		default:
			return errors.New("整数类型无效")
		}
		if dst.OverflowInt(n) {
			return errors.New("整数超出存档范围")
		}
		dst.SetInt(n)
	case reflect.Float32, reflect.Float64:
		if src.Kind() != reflect.Float32 && src.Kind() != reflect.Float64 {
			return errors.New("坐标类型无效")
		}
		n := src.Float()
		if math.IsNaN(n) || math.IsInf(n, 0) || dst.OverflowFloat(n) {
			return errors.New("坐标超出有效范围")
		}
		dst.SetFloat(n)
	}
	return nil
}
func copyFields(dst, src any) error {
	return matching(reflect.ValueOf(dst).Elem(), reflect.ValueOf(src))
}

func Convert(a *Archive) (*Plan, error) {
	p := &Plan{SourcePath: a.Path, UID: a.UID, PlayerID: a.PlayerID, Name: a.Main.PlayerName, SHA256: a.Digest, Homes: map[uint32]*model.SceneGardenData{}, Counts: map[string]int{}, Warnings: append([]string(nil), a.Warnings...), Sources: map[string][]string{}, SnapshotPolicy: "副本按地图保留，兼容索引选最后采集的整份快照；本人家园选最大布局快照，不拼接"}
	s := &model.Player{Item: &model.ItemModel{}, Character: model.DefaultCharacterModel(), Scene: &model.SceneModel{WorldLevel: a.Main.WorldLevel, CurPetInstanceId: a.Main.PetInstanceId}, Dungeon: &model.DungeonModel{}, Progress: &model.CapturedProgress{SourceUID: a.UID, SourcePlayerID: a.PlayerID, UnlockFunctions: append([]uint32{}, a.Main.UnlockFunctions...)}}
	if len(a.LifeHistory) > 0 {
		s.Progress.LifeHistory = map[uint32]*wire.GetOneTypeLifePictorialBookCountRsp{}
		for kind, record := range a.LifeHistory {
			s.Progress.LifeHistory[kind] = pb.Clone(record.Response).(*wire.GetOneTypeLifePictorialBookCountRsp)
		}
	}
	p.Player = s
	p.WorldLevelOnly = a.WorldLevelOnly
	p.ProgressOnly = a.ProgressOnly
	p.BlessingTreeOnly = a.BlessingTreeOnly
	p.ShopHistoryOnly = a.ShopHistoryOnly
	if len(a.SocialLists) > 0 {
		s.Progress.SocialLists = map[uint32]*wire.FriendRsp{}
		for kind, record := range a.SocialLists {
			s.Progress.SocialLists[kind] = pb.Clone(record.Response).(*wire.FriendRsp)
			p.Sources[fmt.Sprintf("social/%d", kind)] = []string{record.Source}
		}
	}
	p.Basic = &db.OFGameBasic{}
	if err := copyFields(p.Basic, a.Main); err != nil {
		return nil, err
	}
	p.Basic.NickName = a.Main.PlayerName
	if a.Main.Appearance != nil {
		if err := copyFields(p.Basic, a.Main.Appearance); err != nil {
			return nil, err
		}
	}
	if a.Main.Team != nil {
		s.Team = &model.TeamModel{TeamInfo: &model.TeamInfo{}}
		if err := copyFields(s.Team.TeamInfo, a.Main.Team); err != nil {
			return nil, err
		}
	}
	s.Character.PlacedCharacters = append([]uint32{}, a.Main.PlacedCharacters...)
	if a.Main.QuestDetail != nil {
		s.Progress.Quest = pb.Clone(a.Main.QuestDetail).(*wire.QuestDetail)
	}
	if !a.BlessingTreeOnly && !a.ShopHistoryOnly && s.ImportDailyTaskArchive(a.Main.DailyTask) {
		p.Warnings = append(p.Warnings, "保留原Main四槽任务快照：归档日期未知，独立于每图Side日程，不把原兑换额度当今天可领或补造2601 progress")
	}
	for _, c := range a.Main.Characters {
		if err := p.character(c); err != nil {
			return nil, err
		}
	}
	for _, counter := range a.Main.FurnitureItemInfo {
		if counter.Num < 0 {
			return nil, errors.New("已摆放家具计数为负数")
		}
		s.Item.GetFurnitureItemMap()[counter.ItemId] = &model.FurnitureItemInfo{ItemId: counter.ItemId, Num: counter.Num}
	}
	for _, record := range a.Records {
		p.importWorldRecord(record)
		if s.ImportGameplayMessage(record.Message, a.PlayerID, p.SHA256+":"+record.Source) {
			p.Sources["gameplay/"+string(record.Message.ProtoReflect().Descriptor().Name())] = append(p.Sources["gameplay/"+string(record.Message.ProtoReflect().Descriptor().Name())], record.Source)
		}
		s.ImportActivityMessage(record.Message)
		if s.ImportShopMessage(record.Message) {
			p.Sources["shop/purchase"] = append(p.Sources["shop/purchase"], record.Source)
		}
		switch m := record.Message.(type) {
		case *wire.FriendRsp:
			// FriendRsp does not echo the requested list type. Keep profile
			// evidence without inventing friendship, application or blacklist rows.
			for _, contact := range m.Info {
				if contact == nil || contact.Info == nil || contact.Info.PlayerLabel == 0 || contact.Info.PlayerId == 0 || contact.Info.PlayerLabel == a.UID {
					continue
				}
				if s.Progress.Contacts == nil {
					s.Progress.Contacts = map[uint32]*wire.FriendBriefInfo{}
				}
				uid := contact.Info.PlayerLabel
				if s.Progress.Contacts[uid] == nil && len(s.Progress.Contacts) >= 5000 {
					return nil, errors.New("社交资料条数超过自动恢复上限")
				}
				s.Progress.Contacts[uid] = pb.Clone(contact).(*wire.FriendBriefInfo)
				p.Sources[fmt.Sprintf("contact/%d", uid)] = append(p.Sources[fmt.Sprintf("contact/%d", uid)], record.Source)
			}
		case *wire.GetLifeInfoRsp:
			if m.LifeBaseInfo == nil {
				return nil, errors.New("生活响应缺少职业标识，不能自动导入")
			}
			kind := m.LifeBaseInfo.LifeType
			if _, ok := wire.LifeType_name[int32(kind)]; !ok || kind == wire.LifeType_LifeType_None {
				return nil, errors.New("生活响应包含未知职业，不能自动导入")
			}
			if (m.LifeSkill != nil && m.LifeSkill.LifeType != kind) || (m.LifeAchieve != nil && m.LifeAchieve.LifeType != kind) {
				return nil, errors.New("生活等级、技能与成就的职业归属不一致")
			}
			if s.Progress.Life == nil {
				s.Progress.Life = map[uint32]*wire.GetLifeInfoRsp{}
			}
			s.Progress.Life[uint32(kind)] = pb.Clone(m).(*wire.GetLifeInfoRsp)
			p.Sources[fmt.Sprintf("life/%d", kind)] = append(p.Sources[fmt.Sprintf("life/%d", kind)], record.Source)
		case *wire.GetWeaponRsp:
			for _, item := range m.Weapons {
				if err := p.weapon(item, 0); err != nil {
					return nil, err
				}
			}
		case *wire.GetArmorRsp:
			for _, item := range m.Armors {
				if err := p.armor(item, 0); err != nil {
					return nil, err
				}
			}
		case *wire.GetPosterRsp:
			for _, item := range m.Posters {
				if err := p.poster(item, 0); err != nil {
					return nil, err
				}
			}
		case *wire.PackNotice:
			for _, detail := range m.Items {
				if err := p.detail(detail); err != nil {
					return nil, err
				}
			}
		case *wire.GetAllCharacterEquipRsp:
			if err := p.equipped(m); err != nil {
				return nil, err
			}
		case *wire.GetCharacterAchievementListRsp:
			s.RestoreCharacterMedals(m)
		case *wire.TreasureIllustrationInfoRsp:
			s.RestoreExhibitReceipts(m)
		case *wire.GetPetRsp:
			if err := p.pets(m); err != nil {
				return nil, err
			}
		case *wire.GetGardenInfoRsp:
			p.HomePreferences = m.GardenInfo
		case *wire.PlayerAbilityListRsp:
			if s.Abilities == nil {
				s.Abilities = map[uint32]uint32{}
			}
			for _, v := range m.AbilityList {
				if v != nil {
					s.Abilities[v.AbilityId] = max(s.Abilities[v.AbilityId], v.Level)
				}
			}
		case *wire.AchieveActionUnLockNotice:
			s.Progress.Actions = pb.Clone(m).(*wire.AchieveActionUnLockNotice)
		case *wire.GardenFurnitureSchemeRsp:
			for id, name := range m.Schemes {
				s.GetGardenModel().GetGardenSchemeInfo(id).SchemeName = name
			}
		case *wire.SceneProcessListRsp:
			p.SceneProcessesObserved = true
			s.Progress.SceneProcesses = m.SceneProcessList
		case *wire.GetCollectMoonInfoRsp:
			s.MergeMoonSnapshot(m)
		}
	}
	seenDungeons := map[uint32]uint32{}
	var sceneOwnership sceneHistoryOwnership
	for _, record := range a.Scenes {
		scene := record.Scene
		if scene.SceneId == 0 {
			continue
		}
		if scene.SceneId == 9999 && !a.Owns(scene) {
			continue
		}
		scene = sceneOwnership.forImport(a, record)
		info := s.Scene.GetSceneInfo(scene.SceneId)
		oldCaptured := info.Captured
		info.Captured = pb.Clone(scene).(*wire.SceneData)
		if oldCaptured != nil {
			for _, f := range oldCaptured.Flags {
				s.MergeFlag(scene.SceneId, f)
			}
		}
		for _, v := range scene.Challenges {
			s.MergeChallenge(v)
		}
		for _, v := range scene.Riddles {
			s.MergeRiddle(v)
		}
		for _, v := range scene.Collections {
			target := info.GetCollectionInfo(wire.ECollectionType(v.Type))
			if err := copyFields(target, v); err != nil {
				return nil, err
			}
			if moons := s.Progress.Moons[scene.SceneId]; moons != nil {
				s.MergeMoonSnapshot(moons)
			}
		}
		for _, v := range scene.Areas {
			target := &model.AreaData{}
			if err := copyFields(target, v); err != nil {
				return nil, err
			}
			info.GetAreaDatas()[v.AreaId] = target
		}
		for _, v := range scene.GatherLimits {
			target := &model.GatherLimit{}
			if err := copyFields(target, v); err != nil {
				return nil, err
			}
			info.GetGatherLimits()[v.GatherType] = target
		}
		for _, v := range scene.TreasureBoxes {
			target := &model.TreasureBox{}
			if err := copyFields(target, v); err != nil {
				return nil, err
			}
			info.GetTreasurBoxs()[v.Index] = target
		}
		for _, d := range scene.Dungeons {
			target := &model.DungeonInfo{}
			if err := copyFields(target, d); err != nil {
				return nil, err
			}
			target.TeamInfo = model.TeamInfo{Char1: d.Char1, Char2: d.Char2, Char3: d.Char3}
			if old, ok := seenDungeons[d.DungeonId]; ok && old != scene.SceneId {
				p.DungeonConflicts = append(p.DungeonConflicts, d.DungeonId)
			}
			seenDungeons[d.DungeonId] = scene.SceneId
			if s.Dungeon.SceneDungeons == nil {
				s.Dungeon.SceneDungeons = map[uint32]map[uint32]*model.DungeonInfo{}
			}
			if s.Dungeon.SceneDungeons[scene.SceneId] == nil {
				s.Dungeon.SceneDungeons[scene.SceneId] = map[uint32]*model.DungeonInfo{}
			}
			s.Dungeon.SceneDungeons[scene.SceneId][d.DungeonId] = target
			s.Dungeon.GetDungeonMap()[d.DungeonId] = target
			p.Sources[fmt.Sprintf("dungeon/%d/%d", scene.SceneId, d.DungeonId)] = append(p.Sources[fmt.Sprintf("dungeon/%d/%d", scene.SceneId, d.DungeonId)], record.Source)
		}
		if scene.SceneId == 9999 && a.Owns(scene) && scene.SceneGardenData != nil {
			current := p.Homes[scene.SceneId]
			garden := scene.SceneGardenData
			if current == nil || len(garden.GardenFurnitureInfoMap) > len(current.GardenFurnitureInfoMap) {
				home := &model.SceneGardenData{SceneId: scene.SceneId, PlacedCharacterMap: scene.PlacedCharacters}
				if err := copyFields(home, garden); err != nil {
					return nil, err
				}
				p.Homes[scene.SceneId] = home
			}
		}
	}
	p.Counts = map[string]int{"characters": len(s.Character.CharacterMap), "weapons": len(s.Item.ItemWeaponMap), "armor": len(s.Item.ItemArmorMap), "posters": len(s.Item.ItemPosterMap), "pets": len(s.Item.ItemPetInfoMap), "scenes": len(s.Scene.SceneMap), "dungeons": len(s.Dungeon.DungeonMap), "furniture_counters": len(s.Item.FurnitureItemMap)}
	p.Counts["life_professions"] = len(s.Progress.Life)
	if a.WorldLevelManual != nil {
		s.MergeWorldLevelCorrection(a.WorldLevelManual)
		p.WorldLevelManual = s.WorldHistory().WorldLevelManual
		s.WorldHistory().Sources[p.SHA256+":world-level-evidence.json"] = a.WorldLevelMarkerSHA
		p.Warnings = append(p.Warnings, "此补充包含用户授权的人工世界等级修正；原始响应不变，不代表相关副本实际通关")
	}
	p.worldCounts()
	sceneOwnership.report(p)
	p.Counts["life_history_professions"] = len(s.Progress.LifeHistory)
	p.Counts["player_abilities"] = len(s.Abilities)
	p.Counts["social_contacts"] = len(s.Progress.Contacts)
	p.Counts["social_lists"] = len(s.Progress.SocialLists)
	for kind, list := range s.Progress.SocialLists {
		p.Counts[fmt.Sprintf("social_type_%d", kind)] = len(list.Info)
	}
	if len(s.Progress.Contacts) > 0 {
		if len(s.Progress.SocialLists) == 0 {
			p.Warnings = append(p.Warnings, "原社交资料按 UID 保留；旧包缺少可配对的列表分类，可用保留原始请求的新版账号包补充好友资料")
		} else {
			p.Warnings = append(p.Warnings, "已按采集请求恢复好友、申请与黑名单分类；未迁入的好友以离线资料显示，已收藏的家园可拜访")
		}
	}
	if len(s.Progress.Life) > 0 {
		p.Warnings = append(p.Warnings, "生活图鉴历史制作次数尚未恢复，界面显示零次不代表原服历史为零；已保留的等级、技能和成就不能用于反推次数")
	}
	for _, life := range s.Progress.Life {
		p.Counts["life_skills"] += len(life.GetLifeSkill().GetLifeSkillInfo())
		p.Counts["life_achievements"] += len(life.GetLifeAchieve().GetLifeAchieve_())
		p.Counts["life_rewarded_achievements"] += len(life.GetLifeAchieve().GetRewardedLifeAchieveIdLst())
	}
	if len(s.Progress.Life) < 6 {
		p.Warnings = append(p.Warnings, fmt.Sprintf("生活职业仅观测到 %d/6 类；未观测职业保留已有记录，新账号显示初始状态", len(s.Progress.Life)))
	}
	for _, records := range s.Dungeon.SceneDungeons {
		p.Counts["dungeon_snapshots"] += len(records)
	}
	for sceneID := range s.Scene.SceneMap {
		if sceneID != 9999 {
			p.Counts["world_scenes"]++
		}
	}
	for _, home := range p.Homes {
		p.Counts["furniture_objects"] += len(home.GardenFurnitureInfoMap)
	}
	sort.Slice(p.DungeonConflicts, func(i, j int) bool { return p.DungeonConflicts[i] < p.DungeonConflicts[j] })
	unique := p.DungeonConflicts[:0]
	for _, id := range p.DungeonConflicts {
		if len(unique) == 0 || unique[len(unique)-1] != id {
			unique = append(unique, id)
		}
	}
	p.Counts["dungeon_conflicts"] = len(unique)
	p.DungeonConflicts = unique
	if len(p.DungeonConflicts) > 32 {
		p.DungeonConflicts = p.DungeonConflicts[:32]
	}
	if len(p.DungeonConflicts) > 0 {
		p.Warnings = append(p.Warnings, "副本存在跨地图记录，已分别保留；全局兼容索引采用最后采集的整份快照")
	}
	p.Warnings = append(p.Warnings, "缺少明确归属的奖励、档案及活动响应仅保留，不推测已完成或已领奖")
	p.Warnings = append(p.Warnings, "未观测的进度保持未知；旧卡池快照不会覆盖本服新的抽取与保底状态")
	if a.ManualAbyss != nil {
		s.MergeManualAbyss(a.ManualAbyss)
		p.ManualAbyss = a.ManualAbyss
		p.Warnings = append(p.Warnings, fmt.Sprintf("用户授权人工通关：本服赛季 %d 的 %d 个普通层；参考用时来自本服基础通关配置，并非实战或官服历史，不参与排行、不自动领奖", a.ManualAbyss.SeasonID, len(a.ManualAbyss.StageClears)))
		if entry := a.ManualAbyss.EntryPrerequisite; entry != nil {
			p.Warnings = append(p.Warnings, fmt.Sprintf("仅补当前赛季必要入口前置：永久季 %d 关卡 %d，人工参考 %d 毫秒；不补其他永久历史或挑战层", entry.SeasonID, entry.DungeonID, entry.ReferenceFinishTimeMS))
		}
	}
	s.HydrateGameplayGacha()
	p.gameplayCounts()
	p.Counts["shop_purchase_grids"] = s.ObservedShopPurchaseGrids()
	if p.Counts["shop_purchase_grids"] > 0 {
		p.Warnings = append(p.Warnings, "商店历史只保留已观测个人购买状态：永久限购按较大次数补齐；刷新期无法确认的旧次数不套到本期；不是完整付款历史，也不据服装拥有状态推算购买")
	}
	if a.BlessingTreeOnly {
		p.initBlessingTreeEvidence()
	}
	if a.ProgressOnly && !a.BlessingTreeOnly && !a.ShopHistoryOnly {
		h := s.GameplayState()
		if h.Sources == nil {
			h.Sources = map[string]string{}
		}
		h.Sources[p.SHA256+":progress-evidence.json"] = a.ProgressMarkerSHA
		for path, digest := range a.ProgressSourceHashes {
			h.Sources[p.SHA256+":"+path] = digest
		}
	}
	if err := p.validate(); err != nil {
		return nil, err
	}
	p.Blockers = missingReferences(p.Player)
	if p.ProgressOnly {
		p.Blockers = append(p.Blockers, "这份档案仅供进度补充，不能完整导入账号")
	}
	if p.WorldLevelOnly {
		p.Blockers = append(p.Blockers, "这份档案仅供世界等级历史补充，不能作为完整账号存档导入")
	}
	return p, nil
}

func (p *Plan) character(c *wire.Character) error {
	if c == nil || c.CharacterId == 0 {
		return errors.New("角色编号无效")
	}
	target := &model.CharacterInfo{}
	target.RestoredPresets = true
	if err := copyFields(target, c); err != nil {
		return err
	}
	target.ItemBaseInfo = &model.ItemBaseInfo{ItemId: c.CharacterId, Num: 1, ItemType: wire.EBagItemTag_EBagItemTag_Card}
	target.EquipmentPresetList = map[uint32]*model.EquipmentPreset{}
	for _, v := range c.EquipmentPresets {
		t := &model.EquipmentPreset{PresetIndex: v.PresetIndex, WeaponInstanceId: v.Weapon, Armors: map[wire.EEquipType]*model.ArmorInfo{}, Posters: map[wire.PosterIndex]*model.PosterInfo{}}
		for _, x := range v.Armors {
			if x.ArmorId != 0 {
				t.Armors[x.EquipType] = &model.ArmorInfo{EquipType: x.EquipType, InstanceId: x.ArmorId}
			}
		}
		for _, x := range v.Posters {
			if x.PosterId != 0 {
				t.Posters[x.PosterIndex] = &model.PosterInfo{PosterIndex: x.PosterIndex, InstanceId: x.PosterId}
			}
		}
		target.EquipmentPresetList[v.PresetIndex] = t
	}
	target.OutfitPresetList = map[uint32]*model.OutfitPreset{}
	for _, v := range c.OutfitPresets {
		t := &model.OutfitPreset{}
		if err := copyFields(t, v); err != nil {
			return err
		}
		target.OutfitPresetList[v.PresetIndex] = t
	}
	target.CharacterSkillList = map[uint32]*model.CharacterSkill{}
	for _, v := range c.CharacterSkillList {
		t := &model.CharacterSkill{}
		if err := copyFields(t, v); err != nil {
			return err
		}
		target.CharacterSkillList[v.SkillId] = t
	}
	target.Achievement = &model.CharacterAchievement{HasRewardedIds: append([]uint32{}, c.RewardedAchievementIdLst...), RewardedIndexLst: append([]uint32{}, c.RewardIndexLst...)}
	p.Player.Character.CharacterMap[c.CharacterId] = target
	return nil
}
func (p *Plan) weapon(v *wire.WeaponInstance, pack wire.PackType) error {
	if v == nil || v.InstanceId == 0 || v.WeaponId == 0 {
		return errors.New("武器实例编号无效")
	}
	m := p.Player.Item.GetItemWeaponMap()
	if old := m[v.InstanceId]; old != nil && old.WeaponId != v.WeaponId {
		return errors.New("同一武器实例对应多个物品")
	}
	t := &model.ItemWeaponInfo{}
	if err := copyFields(t, v); err != nil {
		return err
	}
	t.ItemBaseInfo = &model.ItemBaseInfo{ItemId: v.WeaponId, Num: 1, ItemType: wire.EBagItemTag_EBagItemTag_Weapon, PackType: pack}
	m[v.InstanceId] = t
	return p.index(v.InstanceId)
}
func (p *Plan) armor(v *wire.ArmorInstance, pack wire.PackType) error {
	if v == nil || v.InstanceId == 0 || v.ArmorId == 0 {
		return errors.New("护甲实例编号无效")
	}
	m := p.Player.Item.GetItemArmorMap()
	if old := m[v.InstanceId]; old != nil && old.ArmorId != v.ArmorId {
		return errors.New("同一护甲实例对应多个物品")
	}
	t := &model.ItemArmorInfo{}
	if err := copyFields(t, v); err != nil {
		return err
	}
	t.ItemBaseInfo = &model.ItemBaseInfo{ItemId: v.ArmorId, Num: 1, ItemType: wire.EBagItemTag_EBagItemTag_Armor, PackType: pack}
	m[v.InstanceId] = t
	return p.index(v.InstanceId)
}
func (p *Plan) poster(v *wire.PosterInstance, pack wire.PackType) error {
	if v == nil || v.InstanceId == 0 || v.PosterId == 0 {
		return errors.New("海报实例编号无效")
	}
	m := p.Player.Item.GetItemPosterMap()
	if old := m[v.InstanceId]; old != nil && old.PosterId != v.PosterId {
		return errors.New("同一海报实例对应多个物品")
	}
	t := &model.ItemPosterInfo{}
	if err := copyFields(t, v); err != nil {
		return err
	}
	t.ItemBaseInfo = &model.ItemBaseInfo{ItemId: v.PosterId, Num: 1, ItemType: wire.EBagItemTag_EBagItemTag_Poster, PackType: pack}
	m[v.InstanceId] = t
	return p.index(v.InstanceId)
}
func (p *Plan) index(n uint32) error {
	if n >= math.MaxUint32-1 {
		return errors.New("物品实例分配器将溢出")
	}
	if n > p.Player.Item.InstanceIndex {
		p.Player.Item.InstanceIndex = n
	}
	return nil
}
func (p *Plan) validate() error {
	data, err := json.Marshal(p.Player)
	if err != nil {
		return err
	}
	var back model.Player
	if err = json.Unmarshal(data, &back); err != nil {
		return err
	}
	if back.Item == nil || len(back.Item.ItemWeaponMap) != p.Counts["weapons"] {
		return errors.New("当前核心存档读回核对失败")
	}
	return nil
}
