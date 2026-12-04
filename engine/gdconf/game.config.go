package gdconf

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/bytedance/sonic"

	"gucooing/lolo/config"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/protocol/excel"
	"gucooing/lolo/protocol/proto"
)

var cc *GameConfig

type GameConfig struct {
	dyes                 map[uint32]*excel.DyeDataConfigure
	intimacyStages       []*excel.IntimacyStageConfigure
	historicalShops      *historicalShopCatalog
	DailyQuests          *DailyQuestCatalog
	MoonCollections      *MoonCollectionGeometry
	RandomTasks          *RandomTaskCatalog
	MapDailies           map[uint32]MapDailyDefinition
	EmoteAssets          *EmoteAssetQualification
	CashShop             *CashShopPolicy
	DailyMail            *DailyMailPolicy
	GiftBags             map[uint32]*GiftBagDefinition
	SceneTypes           map[uint32]int32
	SceneProgressTotals  map[uint32]uint32
	Archaeology          *ArchaeologyCatalog
	Pets                 *PetCatalog
	MapEvents            *MapEventCatalog
	ActivityChestRewards *ActivityChestRewardPolicy
	StaticChestRewards   *StaticChestRewardPolicy
	GachaRewards         *GachaRewardPolicy
	Progression          *ProgressionCatalog
	PreservedWorld       *PreservedWorldCatalog
	Activities           *ActivityCatalog
	LifeUtility          *LifeUtilityConfig
	dataPath             string
	baseResPath          string
	excelPath            string
	configPath           string

	Excel          *Excel
	Config         *Config
	Data           *Data
	Life           map[proto.LifeType]*LifeConfig
	Fishing        *FishingConfig
	Gameplay       *GameplayRules
	WeaponRewards  *WeaponRewardEligibility
	GameplayLevels map[uint32]*excel.PlayerLevelConfigure
	WorldLevels    map[uint32]*excel.WorldLevelConfigure
}

func LoadGameConfig() *GameConfig {
	cfg := config.GetResources()
	c := new(GameConfig)
	c.dataPath = cfg.GetDataPath()
	c.baseResPath = cfg.GetResourcePath()
	log.App.Debug("开始读取资源文件")
	startTime := time.Now()
	c.load()
	endTime := time.Now()
	cc = c
	runtime.GC()
	log.App.Debugf("读取资源完成,用时:%s", endTime.Sub(startTime))
	return c
}

func (g *GameConfig) load() {
	// 验证文件夹是否存在
	if dirInfo, err := os.Stat(g.dataPath); err != nil || !dirInfo.IsDir() {
		info := fmt.Sprintf("找不到文件夹:%s 请检查config.Resources.DataPath 配置,err:%s", g.dataPath, err)
		panic(info)
	}
	g.dataPath += "/"
	g.Data = new(Data)

	// 验证文件夹是否存在
	g.excelPath = g.baseResPath + "/Excel"
	if dirInfo, err := os.Stat(g.excelPath); err != nil || !dirInfo.IsDir() {
		info := fmt.Sprintf("找不到文件夹:%s 请检查config.Resources.ResourcePath 配置,err:%s", g.excelPath, err)
		panic(info)
	}
	g.excelPath += "/"
	g.Excel = new(Excel)

	// 验证文件夹是否存在
	g.configPath = g.baseResPath + "/Config"
	if dirInfo, err := os.Stat(g.configPath); err != nil || !dirInfo.IsDir() {
		info := fmt.Sprintf("找不到文件夹:%s 请检查config.Resources.ResourcePath 配置,err:%s", g.configPath, err)
		panic(info)
	}
	g.configPath += "/"
	g.Config = new(Config)

	// data
	g.loadConstant()
	g.loadClientVersion()
	g.loadGachaProbability()
	g.loadGachaRewardPolicy()
	g.loadRsaPem()
	g.loadNotice()

	// excel
	g.loadAchieve()
	g.loadHead()
	g.loadCharacter()
	g.loadItem()
	g.loadWeapon()
	g.loadGacha()
	g.loadQuest()
	g.loadPlayerUnlock()
	g.loadPlayerAbility()
	g.loadStory()
	g.loadFashion()
	g.loadDyes()
	g.loadArmor()
	g.loadPoster()
	g.loadInscription()
	g.loadGlobalConfig()
	g.loadIntimacyLevels()
	g.loadChat()
	g.loadShop()
	g.loadAbility()
	g.loadSpell()
	g.loadCollectionItem()
	g.loadReward()
	var dailyQuestError error
	g.DailyQuests, dailyQuestError = LoadDailyQuestCatalog(g)
	if dailyQuestError != nil {
		panic(dailyQuestError)
	}
	if err := g.loadRandomTasks(); err != nil {
		panic(err)
	}
	g.loadGather()
	g.loadDungeon()
	g.loadFlag()
	g.loadManual()
	g.loadHomeItem()
	g.loadMake()
	g.loadHandicraft()
	g.loadLife()
	g.loadFishing()
	g.loadTreasureBox()
	g.loadMonster()
	g.loadProgression()
	if err := g.loadGiftBags(); err != nil {
		panic(err)
	}
	if err := g.loadDailyMailPolicy(); err != nil {
		panic(err)
	}
	if err := g.loadCashShopPolicy(); err != nil {
		panic(err)
	}
	if err := g.loadHistoricalShops(); err != nil {
		panic(err)
	}
	if err := g.loadEmoteAssets(); err != nil {
		panic(err)
	}

	// config
	g.loadSceneConfig()
	if err := g.loadSceneTypes(); err != nil {
		panic(err)
	}
	if err := g.loadMoonCollectionGeometry(); err != nil {
		panic(err)
	}
	if err := g.loadMapEvents(); err != nil {
		panic(err)
	}
	if err := g.loadArchaeology(); err != nil {
		panic(err)
	}
	if err := g.loadPetCatalog(); err != nil {
		panic(err)
	}
	g.loadMapDailyDefinitions()
	if err := g.loadStaticChestRewards(); err != nil {
		panic(err)
	}
	if err := g.loadActivityChestPolicy(); err != nil {
		panic(err)
	}
	var worldErr error
	g.PreservedWorld, worldErr = LoadPreservedWorld(g.baseResPath)
	if worldErr != nil {
		panic(worldErr)
	}
	var activityErr error
	g.Activities, activityErr = LoadActivityCatalog(g.baseResPath)
	if activityErr != nil {
		panic(activityErr)
	}
	if _, activityErr = ReloadActivityPolicy(filepath.Join(g.dataPath, "ActivityPolicy.json"), g.Activities); activityErr != nil {
		panic(activityErr)
	}
}

type Data struct {
	Constant          *Constant
	ClientVersion     *ClientVersion
	GachaProbabilitys map[int32]*GachaProbability
	RsaPem            *RsaPem
	Notice            *Notice
}

type Excel struct {
	Achieve        *Achieve
	Head           *Head
	Character      *Character
	Item           *Item
	Weapon         *Weapon
	Gacha          *Gacha
	Quest          *Quest
	PlayerUnlock   *PlayerUnlock
	PlayerAbility  *PlayerAbility
	Story          *Story
	Fashion        *Fashion
	Armor          *Armor
	Poster         *Poster
	Inscription    *Inscription
	GlobalConfig   *GlobalConfig
	Chat           *Chat
	Shop           *Shop
	Ability        *Ability
	Spell          *Spell
	CollectionItem *CollectionItem
	Reward         *Reward
	Gather         *Gather
	Dungeon        *Dungeon
	Flag           *Flag
	Manual         *Manual
	HomeItem       *HomeItem
	Make           *Make
	Handicraft     *Handicraft
	TreasureBox    *TreasureBox
	Monster        *Monster
}

type Config struct {
	SceneConfig *SceneConfig
}

func ReadJson[T any](path, name string, t *T) {
	file, err := os.ReadFile(path + name)
	if err != nil {
		log.App.Errorf("文件:%s 读取失败,err:%s", name, err)
		return
	}
	if err := sonic.Unmarshal(file, t); err != nil {
		log.App.Errorf("文件:%s 解析失败,err:%s", name, err)
		return
	}
	log.App.Infof("文件:%s 读取成功", name)
}

func ReadFile(ajx *[]byte, path string) {
	file, err := os.ReadFile(path)
	if err != nil {
		log.App.Errorf("文件:%s 读取失败,err:%s", path, err)
		return
	}
	*ajx = file
}
