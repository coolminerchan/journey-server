package model

import (
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/pkg/world"
	"sync"
	"time"

	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
)

var (
	ChannelTick   = 50 * time.Millisecond // 50 毫秒
	OneSTickCount int64
)

// 全服配置
type WorldTask struct {
	seed        int64
	tickCount   int64
	curDay      int64 // 当前天数
	weatherType proto.WeatherType
}

func NewWorldTask() *WorldTask {
	return &WorldTask{
		seed:        time.Now().Unix(),
		tickCount:   0,
		curDay:      0,
		weatherType: proto.WeatherType_WeatherType_Sunny,
	}
}

func (w *WorldTask) Tick() {
	w.tickCount++
	// 时间帧递进
	if w.tickCount != 0 && w.tickCount%(OneSTickCount*61) == 0 {
		if w.Hour() == 0 {
			w.curDay++
		}
		w.weatherType = world.CalcWeather(w.seed, w.curDay, w.Hour())
	}
}

// The client displays TodTime in seconds of the day (timeline = TodTime / 3600).
// The wire cycle is shorter than 24 hours. Use its actual wrap for scheduling.
const SceneClockPeriod int64 = 28 * 61
const SceneClockEvening int64 = 19 * 3600 / 48

func (w *WorldTask) SceneClock() (int64, time.Duration) {
	return w.tickCount / OneSTickCount, ChannelTick * time.Duration(OneSTickCount)
}

func (w *WorldTask) TodTime() uint32 {
	elapsed, _ := w.SceneClock()
	return uint32((elapsed % SceneClockPeriod) * 48)
}

func (w *WorldTask) Hour() int64 {
	return (w.tickCount / OneSTickCount / 61) % 24
}

func (w *WorldTask) Day(h int64) int64 {
	return w.curDay + (w.Hour()+h)/24
}

func (w *WorldTask) Weather() proto.WeatherType {
	return w.weatherType
}

func (w *WorldTask) CalcWeather(day, h int64) proto.WeatherType {
	return world.CalcWeather(w.seed, day, h)
}

func (w *WorldTask) TodSeq() int64 {
	return w.tickCount / (OneSTickCount * 61)
}

func CopyVector3(rot *proto.Vector3) *proto.Vector3 {
	return &proto.Vector3{
		X: rot.X,
		Y: rot.Y,
		Z: rot.Z,
	}
}

type SceneModel struct {
	WorldLevelProgress *WorldLevelProgress   `json:"worldLevelProgress,omitempty"`
	WorldLevel         uint32                `json:"worldLevel,omitempty"`          // 世界等级
	CurPetInstanceId   uint32                `json:"cur_pet_instance_id,omitempty"` // 当前携带的宠物索引
	SceneMap           map[uint32]*SceneInfo `json:"sceneMap,omitempty"`
}

func (s *Player) GetSceneModel() *SceneModel {
	if s.Scene == nil {
		s.Scene = new(SceneModel)
	}
	return s.Scene
}

func (sm *SceneModel) GetWorldLevel() uint32 {
	return sm.WorldLevel
}

func (sm *SceneModel) GetCurPetInstanceId() uint32 {
	return sm.CurPetInstanceId
}

func (sm *SceneModel) GetSceneMap() map[uint32]*SceneInfo {
	if sm.SceneMap == nil {
		sm.SceneMap = make(map[uint32]*SceneInfo)
	}
	return sm.SceneMap
}

func (sm *SceneModel) GetSceneInfo(sceneId uint32) *SceneInfo {
	list := sm.GetSceneMap()
	info, ok := list[sceneId]
	if !ok {
		info = &SceneInfo{
			SceneId:     sceneId,
			Collections: make(map[proto.ECollectionType]*CollectionInfo),
		}
		list[sceneId] = info
	}
	return info
}

type SceneInfo struct {
	Captured     *proto.SceneData                          `json:"captured,omitempty"`
	SceneId      uint32                                    `json:"sceneId,omitempty"`
	Collections  map[proto.ECollectionType]*CollectionInfo `json:"collections,omitempty"`  // 收集
	AreaDatas    map[uint32]*AreaData                      `json:"areaDatas,omitempty"`    // 锚点
	GatherLimits map[uint32]*GatherLimit                   `json:"gatherLimits,omitempty"` // 资源点
	TreasureBoxs map[uint32]*TreasureBox                   `json:"treasureBoxs,omitempty"` // 宝箱
}

func (si *SceneInfo) GetCollections() map[proto.ECollectionType]*CollectionInfo {
	if si.Collections == nil {
		si.Collections = make(map[proto.ECollectionType]*CollectionInfo)
	}
	return si.Collections
}

func (si *SceneInfo) GetAreaDatas() map[uint32]*AreaData {
	if si.AreaDatas == nil {
		si.AreaDatas = make(map[uint32]*AreaData)
	}
	return si.AreaDatas
}

// The local row owns the current open/closed state. Device levels are permanent.
func mergeAreaRecord(local *AreaData, archived *proto.AreaData) *AreaData {
	if local == nil {
		return &AreaData{AreaId: archived.AreaId, AreaState: archived.AreaState, Level: max(uint32(1), archived.Level)}
	}
	if archived != nil && archived.Level > local.Level {
		result := *local
		result.Level = archived.Level
		return &result
	}
	return local
}

func (si *SceneInfo) AreaRecord(id uint32) *AreaData {
	row := si.AreaDatas[id]
	for _, old := range si.Captured.GetAreas() {
		if old != nil && old.AreaId == id {
			row = mergeAreaRecord(row, old)
		}
	}
	return row
}

func (si *SceneInfo) AreaRecords() map[uint32]*AreaData {
	rows := make(map[uint32]*AreaData, len(si.AreaDatas))
	for id, row := range si.AreaDatas {
		if row != nil {
			rows[id] = row
		}
	}
	for _, old := range si.Captured.GetAreas() {
		if old != nil {
			rows[old.AreaId] = mergeAreaRecord(rows[old.AreaId], old)
		}
	}
	return rows
}

func (si *SceneInfo) GetGatherLimits() map[uint32]*GatherLimit {
	if si.GatherLimits == nil {
		si.GatherLimits = make(map[uint32]*GatherLimit)
	}
	return si.GatherLimits
}

func (si *SceneInfo) GetTreasurBoxs() map[uint32]*TreasureBox {
	if si.TreasureBoxs == nil {
		si.TreasureBoxs = make(map[uint32]*TreasureBox)
	}
	return si.TreasureBoxs
}

type CollectionInfo struct {
	PreserveMoonHistory bool                               `json:"preserveMoonHistory,omitempty"`
	Type                uint32                             `json:"type,omitempty"`
	ItemMap             map[uint32]*PBCollectionRewardData `json:"itemMap,omitempty"`
	Level               uint32                             `json:"level,omitempty"`
	Exp                 uint32                             `json:"exp,omitempty"`
	LastRefreshTime     time.Time                          `json:"lastRefreshTime,omitempty"`  // 上次刷新时间
	CollectedMoonIds    []uint32                           `json:"collectedMoonIds,omitempty"` // 收集的月亮
}

func (si *SceneInfo) GetCollectionInfo(t proto.ECollectionType) *CollectionInfo {
	list := si.GetCollections()
	info, ok := list[t]
	if !ok {
		info = &CollectionInfo{
			Type:             uint32(t),
			ItemMap:          make(map[uint32]*PBCollectionRewardData),
			Level:            0,
			Exp:              0,
			LastRefreshTime:  time.Now(),
			CollectedMoonIds: make([]uint32, 0),
		}
		list[t] = info
	}
	if info.ItemMap == nil {
		info.ItemMap = map[uint32]*PBCollectionRewardData{}
	}
	if !info.PreserveMoonHistory && time.Now().Add(-4*time.Minute).After(info.LastRefreshTime) {
		switch t {
		case proto.ECollectionType_ECollectionType_CollectMoonPiece:
			info.LastRefreshTime = time.Now()
			info.CollectedMoonIds = make([]uint32, 0)
		}
	}

	return info
}

// Progress uses per-stage costs. At the terminal zero-cost stage experience
// continues accumulating, matching recorded level/exp snapshots.
func (c *CollectionInfo) Advance(scene uint32) {
	catalog := gdconf.GetProgressionCatalog()
	if catalog == nil {
		return
	}
	levels := catalog.CollectionLevels[int32(c.Type)][scene]
	if len(levels) == 0 {
		return
	}
	if c.Level == 0 {
		c.Level = 1
	}
	if c.Exp == ^uint32(0) {
		return
	}
	c.Exp++
	for steps := 0; steps < len(levels); steps++ {
		row, ok := levels[c.Level]
		if !ok || row.NeedExp == 0 || c.Exp < row.NeedExp {
			return
		}
		if _, ok = levels[c.Level+1]; !ok {
			return
		}
		c.Exp -= row.NeedExp
		c.Level++
	}
}

func (c *CollectionInfo) CollectionData() *proto.CollectionData {
	info := &proto.CollectionData{
		Type:    c.Type,
		ItemMap: make(map[uint32]*proto.PBCollectionRewardData),
		Level:   c.Level,
		Exp:     c.Exp,
	}
	for k, v := range c.ItemMap {
		info.ItemMap[k] = v.PBCollectionRewardData()
	}

	return info
}

type PBCollectionRewardData struct {
	ItemId uint32             `json:"itemId,omitempty"`
	Status proto.RewardStatus `json:"status,omitempty"`
}

func (p *PBCollectionRewardData) PBCollectionRewardData() *proto.PBCollectionRewardData {
	return &proto.PBCollectionRewardData{
		ItemId: p.ItemId,
		Status: p.Status,
	}
}

type AreaData struct {
	AreaId    uint32          `json:"areaId,omitempty"`
	AreaState proto.AreaState `json:"areaState,omitempty"`
	Level     uint32          `json:"level,omitempty"`
}

func (a *AreaData) AreaData() *proto.AreaData {
	return &proto.AreaData{
		AreaId:    a.AreaId,
		AreaState: a.AreaState,
		Level:     a.Level,
		Items:     make([]*proto.BaseItem, 0),
	}
}

type GatherLimit struct {
	GatherType          uint32 `json:"gatherType,omitempty"`
	GatherNum           uint32 `json:"gatherNum,omitempty"`
	GatherLimitNum      uint32 `json:"gatherLimitNum,omitempty"`
	LuckyGatherLimitNum uint32 `json:"luckyGatherLimitNum,omitempty"`
}

func (g *GatherLimit) GatherLimit() *proto.GatherLimit {
	return &proto.GatherLimit{
		GatherType:          g.GatherType,
		GatherNum:           g.GatherNum,
		GatherLimitNum:      g.GatherLimitNum,
		LuckyGatherLimitNum: g.LuckyGatherLimitNum,
	}
}

func (si *SceneInfo) SceneGatherLimit() *proto.SceneGatherLimit {
	info := &proto.SceneGatherLimit{
		SceneId:      si.SceneId,
		GatherLimits: make([]*proto.GatherLimit, 0, len(si.GatherLimits)),
	}
	for _, v := range si.GetGatherLimits() {
		alg.AddList(&info.GatherLimits, v.GatherLimit())
	}

	return info
}

func (si *SceneInfo) GetGatherLimit(t uint32) *GatherLimit {
	list := si.GetGatherLimits()
	info, ok := list[t]
	if !ok {
		info = &GatherLimit{
			GatherType:          t,
			GatherNum:           0,
			GatherLimitNum:      0,
			LuckyGatherLimitNum: 0,
		}
		list[t] = info
	}
	return info
}

// 队伍场景信息
func (p *ScenePlayerInfo) JourneyDown(id uint32) bool {
	_, down := p.journeyDown.Load(id)
	return down
}

func (p *ScenePlayerInfo) UpdateJourneyDown(id uint32, down bool) bool {
	if down {
		_, present := p.journeyDown.LoadOrStore(id, true)
		return !present
	}
	_, present := p.journeyDown.LoadAndDelete(id)
	return present
}

type ScenePlayerInfo struct {
	flagMu       sync.Mutex
	flagScene    uint32
	visibleFlags []uint32
	journeyDown sync.Map
	*Player     // 玩家主体
	Pos         *proto.Vector3
	Rot         *proto.Vector3
	Team        *TeamInfo
	SceneId     uint32
	TempPack    *SceneTempPack // 临时背包
}

func (p *ScenePlayerInfo) GetScenePlayerInfo() *ScenePlayerInfo {
	return p
}

func (p *ScenePlayerInfo) GetSceneId() uint32 {
	return p.SceneId
}

func (p *ScenePlayerInfo) SetSceneId(id uint32) {
	if id != 0 {
		p.SceneId = id
	}
}

func (p *ScenePlayerInfo) GetPos() *proto.Vector3 {
	return p.Pos
}

func (p *ScenePlayerInfo) SetPos(pos *proto.Vector3) {
	p.Pos = pos
}

func (p *ScenePlayerInfo) GetRot() *proto.Vector3 {
	return p.Rot
}

func (p *ScenePlayerInfo) SetRot(rot *proto.Vector3) {
	p.Rot = rot
}

func (p *ScenePlayerInfo) GetTeam() *TeamInfo {
	return p.Team
}

func (p *ScenePlayerInfo) SetTeam(team TeamInfo) {
	p.Team = &team
}

func (p *ScenePlayerInfo) GetTempPack() *SceneTempPack {
	if p.TempPack == nil {
		p.TempPack = newSceneTempPack()
	}
	return p.TempPack
}

func NewScenePlayerInfo(p *Player, sceneID *uint32, team *TeamInfo, pos, rot *proto.Vector3) *ScenePlayerInfo {
	if sceneID == nil {
		sceneID = new(gdconf.GetConstant().DefaultSceneId)
	}
	if team == nil {
		team = p.GetTeamModel().GetTeamInfo()
	}
	if pos == nil || rot == nil {
		cfg := gdconf.GetSceneInfo(*sceneID)
		if cfg == nil {
			log.Game.Errorf("sceneId:%v ScenesConfigAsset.json配置文件中没有该场景", *sceneID)
			return nil
		}
		poss, rots := gdconf.GetSceneInfoRandomBorn(cfg.Info.GetBorn())
		pos = gdconf.ConfigVector3ToProtoVector3(poss)
		rot = gdconf.ConfigVector4ToProtoVector3(rots)
	}

	sp := &ScenePlayerInfo{
		Player:   p,
		Pos:      pos,
		Rot:      rot,
		Team:     team,
		SceneId:  *sceneID,
		TempPack: newSceneTempPack(),
	}
	return sp
}

func (p *ScenePlayerInfo) GetPbSceneTeam() (info *proto.SceneTeam) {
	info = &proto.SceneTeam{
		Char1: p.GetPbSceneCharacter(p.Team.Char1),
		Char2: p.GetPbSceneCharacter(p.Team.Char2),
		Char3: p.GetPbSceneCharacter(p.Team.Char3),
	}
	return
}

func (p *ScenePlayerInfo) GetPbSceneCharacter(characterId uint32) (info *proto.SceneCharacter) {
	characterInfo := p.GetCharacterModel().GetCharacterInfo(characterId)
	if characterInfo == nil {
		log.Game.Debugf("玩家:%v队伍角色:%v不存在", p.UserId, characterId)
		return nil
	}
	info = &proto.SceneCharacter{
		Pos:                 p.Pos,
		Rot:                 p.Rot,
		CharId:              characterInfo.CharacterId,
		CharLv:              0, // ok
		CharBreakLv:         0, // ok
		CharStar:            0, // ok
		CharacterAppearance: characterInfo.GetPbCharacterAppearance(),
		OutfitPreset:        p.GetPbSceneCharacterOutfitPreset(characterInfo),
		WeaponId:            0, // ok
		WeaponStar:          0, // ok
		Armors:              make([]*proto.BaseArmor, 0),
		Posters:             make([]*proto.BasePoster, 0),
		GatherWeapon:        0, // ok
		IsDead:              p.JourneyDown(characterId),
		InscriptionId:       0,
		InscriptionLv:       0,
		MpGameWeapon:        p.Player.MPSceneWeapon(characterInfo),
	}
	// 基础
	p.UpdateCharacterBasic(info)
	// 装备
	p.UpdateCharacterEquip(info)
	// 装备
	{
		equipmentPreset := characterInfo.GetEquipmentPreset(characterInfo.InUseEquipmentPresetIndex)
		if equipmentPreset == nil {
			log.Game.Warnf("玩家:%v角色:%v装备序号:%v缺少",
				p.UserId, characterInfo.CharacterId, characterInfo.InUseEquipmentPresetIndex)
		} else {
			// 盔甲
			for _, armor := range equipmentPreset.Armors {
				item := p.GetItemModel().GetItemArmorInfo(armor.InstanceId)
				alg.AddList(&info.Armors, item.BaseArmor())
			}
			// 海报
			for _, poster := range equipmentPreset.Posters {
				item := p.GetItemModel().GetItemPosterInfo(poster.InstanceId)
				alg.AddList(&info.Posters, item.BasePoster())
			}
		}

	}

	return
}

func (p *ScenePlayerInfo) GetPbSceneCharacterOutfitPreset(characterInfo *CharacterInfo) *proto.SceneCharacterOutfitPreset {
	outfit := characterInfo.GetOutfitPreset(characterInfo.InUseOutfitPresetIndex)
	if outfit == nil {
		log.Game.Warnf("玩家:%v角色:%v外貌序号:%v缺少",
			p.UserId, characterInfo.CharacterId, characterInfo.InUseOutfitPresetIndex)
		return nil
	}
	getODS := func(id, index uint32) *proto.OutfitDyeScheme {
		fashionInfo := p.GetItemModel().GetItemFashionInfo(id)
		if fashionInfo == nil ||
			fashionInfo.GetDyeScheme(index) == nil {
			return &proto.OutfitDyeScheme{
				SchemeIndex: 0,
				Colors:      make([]*proto.PosColor, 0),
				IsUnLock:    false,
			}
		}
		return fashionInfo.GetDyeScheme(index).OutfitDyeScheme()
	}
	info := &proto.SceneCharacterOutfitPreset{
		Hat:                    outfit.Hat,
		HatDyeScheme:           getODS(outfit.Hat, outfit.HatDyeSchemeIndex),
		Hair:                   outfit.Hair,
		HairDyeScheme:          getODS(outfit.Hair, outfit.HairDyeSchemeIndex),
		Clothes:                outfit.Clothes,
		ClothDyeScheme:         getODS(outfit.Clothes, outfit.ClothesDyeSchemeIndex),
		Ornament:               outfit.Ornament,
		OrnDyeScheme:           getODS(outfit.Ornament, outfit.OrnamentDyeSchemeIndex),
		HideInfo:               outfit.OutfitHideInfo.OutfitHideInfo(),
		PendTop:                outfit.PendTop,
		PendTopDyeScheme:       getODS(outfit.PendTop, outfit.PendTopDyeSchemeIndex),
		PendChest:              outfit.PendChest,
		PendChestDyeScheme:     getODS(outfit.PendChest, outfit.PendChestDyeSchemeIndex),
		PendPelvis:             outfit.PendPelvis,
		PendPelvisDyeScheme:    getODS(outfit.PendPelvis, outfit.PendPelvisDyeSchemeIndex),
		PendUpFace:             outfit.PendUpFace,
		PendUpFaceDyeScheme:    getODS(outfit.PendUpFace, outfit.PendUpFaceDyeSchemeIndex),
		PendDownFace:           outfit.PendDownFace,
		PendDownFaceDyeScheme:  getODS(outfit.PendDownFace, outfit.PendDownFaceDyeSchemeIndex),
		PendLeftHand:           outfit.PendLeftHand,
		PendLeftHandDyeScheme:  getODS(outfit.PendLeftHand, outfit.PendLeftHandDyeSchemeIndex),
		PendRightHand:          outfit.PendRightHand,
		PendRightHandDyeScheme: getODS(outfit.PendRightHand, outfit.PendRightHandDyeSchemeIndex),
		PendLeftFoot:           outfit.PendLeftFoot,
		PendLeftFootDyeScheme:  getODS(outfit.PendLeftFoot, outfit.PendLeftFootDyeSchemeIndex),
		PendRightFoot:          outfit.PendRightFoot,
		PendRightFootDyeScheme: getODS(outfit.PendRightFoot, outfit.PendRightFootDyeSchemeIndex),
	}

	return info
}

func (p *ScenePlayerInfo) UpdateCharacterBasic(info *proto.SceneCharacter) {
	characterInfo := p.GetCharacterModel().GetCharacterInfo(info.GetCharId())
	if characterInfo == nil || info == nil {
		return
	}
	info.CharLv = characterInfo.Level
	info.CharBreakLv = characterInfo.BreakLevel
	info.CharStar = characterInfo.Star
	info.CharLv = characterInfo.Level
}

func (p *ScenePlayerInfo) UpdateCharacterEquip(info *proto.SceneCharacter) {
	characterInfo := p.GetCharacterModel().GetCharacterInfo(info.GetCharId())
	if characterInfo == nil || info == nil {
		return
	}
	info.GatherWeapon = characterInfo.GatherWeapon
	equipmentPreset := characterInfo.GetEquipmentPreset(characterInfo.InUseEquipmentPresetIndex)
	if equipmentPreset == nil {
		log.Game.Warnf("玩家:%v角色:%v装备序号:%v缺少",
			p.UserId, characterInfo.CharacterId, characterInfo.InUseEquipmentPresetIndex)
	} else {
		// 武器
		weaponInfo := p.GetItemModel().GetItemWeaponInfo(equipmentPreset.WeaponInstanceId)
		if weaponInfo == nil {
			log.Game.Warnf("玩家:%v角色:%v装备-武器:%v缺少",
				p.UserId, characterInfo.CharacterId, equipmentPreset.WeaponInstanceId)
		} else {
			info.WeaponStar = weaponInfo.Star
			info.WeaponId = weaponInfo.WeaponId
		}
	}
}
