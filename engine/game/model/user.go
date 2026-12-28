package model

import (
	"sync"
	"time"

	"github.com/bytedance/sonic"

	"gucooing/lolo/db"
	"gucooing/lolo/pkg/saveformat"

	"gucooing/lolo/pkg/ofnet"
	"gucooing/lolo/protocol/proto"
)

type Player struct {
	JourneyPlatform   string                 `json:"-"`
	VirtualPaidOrders uint32                 `json:"virtualPaidOrders,omitempty"`
	Koi               map[string]*KoiAccount `json:"koi,omitempty"`
	Wardrobe          *WardrobeDyes          `json:"wardrobeDyes,omitempty"`
	saveformat.Header
	BossRush                map[uint32]*BossSeasonRecord  `json:"bossRush,omitempty"`
	Handbook                map[uint32]proto.RewardStatus `json:"handbook,omitempty"`
	Archaeology             *ArchaeologyState             `json:"archaeology,omitempty"`
	PetCapacity             uint32                        `json:"petCapacity,omitempty"`
	PrologueRewarded        bool                          `json:"prologueRewarded,omitempty"`
	MonthCard               *LocalMonthCard               `json:"monthCard,omitempty"`
	Restaurant              map[uint32]*RestaurantState   `json:"restaurant,omitempty"`
	wardrobeRetailReady     bool
	fashionRetailReady      bool
	furnitureRetailReady    bool
	androidEventRetailReady bool
	DailyQuests             *DailyQuestProgress                 `json:"dailyQuests,omitempty"`
	DailyQuestSent          string                              `json:"-"`
	RandomTasks             *RandomTaskProgress                 `json:"randomTasks,omitempty"`
	RandomTaskSent          string                              `json:"-"`
	Multiplayer             *MultiplayerProgress                `json:"multiplayer,omitempty"`
	Intervals               map[string]*IntervalState           `json:"intervals,omitempty"`
	CurrentInterval         string                              `json:"currentInterval,omitempty"`
	FriendGifts             *FriendGiftCounter                  `json:"friendGifts,omitempty"`
	WishList                []*proto.WishListInfo               `json:"wishList,omitempty"`
	GiftWeeks               map[string]uint32                   `json:"giftWeeks,omitempty"`
	SharedRevision          uint64                              `json:"sharedRevision,omitempty"`
	Explorations            map[string]*proto.PlayerExploreInfo `json:"explorations,omitempty"`
	NebulaDirty             map[uint32]bool                     `json:"-"`
	VitalityRecovery        *VitalityRecovery                   `json:"vitalityRecovery,omitempty"`
	VitalityLegacyAnchor    int64                               `json:"-"`
	OfflineExtras           *OfflineExtras                      `json:"offlineExtras,omitempty"`
	MapDailies              *MapDailyProgress                   `json:"mapDailies,omitempty"`
	worldRunMu              sync.RWMutex
	AchievementDirty        map[uint32]bool                   `json:"-"`
	GameplayProgress        *GameplayProgress                 `json:"gameplayProgress,omitempty"`
	QuestProgress           *QuestProgress                    `json:"questProgress,omitempty"`
	SceneCompletions        map[uint32]*SceneCompletionLedger `json:"sceneCompletions,omitempty"`
	Conn                    ofnet.Conn                        `json:"-"`
	Online                  bool                              `json:"-"`
	NetFreeze               bool                              `json:"-"`
	Created                 time.Time                         `json:"-"` // 创建时间
	ActiveTime              time.Time                         `json:"-"` // 上一次活跃时间
	LastSaveTime            time.Time                         `json:"-"` // 上一次数据保存时间
	pendingSave             chan saveResult
	SaveLock                bool                         `json:"-"`                       // 是否在db写入队列中
	UserId                  uint32                       `json:"-"`                       // 玩家id
	NickName                string                       `json:"-"`                       // 玩家昵称
	LoginUUID               string                       `json:"-"`                       // 当前登录uuid
	InstanceIndex           uint32                       `json:"instanceIndex,omitempty"` // 唯一索引生成
	Item                    *ItemModel                   `json:"item,omitempty"`          // 背包
	Character               *CharacterModel              `json:"character,omitempty"`     // 角色
	Team                    *TeamModel                   `json:"team,omitempty"`          // 队伍
	Archive                 *ArchiveModel                `json:"archive,omitempty"`       // 信息记录
	Chat                    *ChatModel                   `json:"chat,omitempty"`          // 聊天
	Gacha                   *GachaModel                  `json:"gacha,omitempty"`         // 卡池
	Garden                  *GardenModel                 `json:"garden,omitempty"`        // 花园
	Shop                    *ShopModel                   `json:"shop,omitempty"`          // 商店
	Scene                   *SceneModel                  `json:"scene,omitempty"`         // 场景信息
	Dungeon                 *DungeonModel                `json:"dungeon,omitempty"`       // 副本
	Progress                *CapturedProgress            `json:"capturedProgress,omitempty"`
	WorldRuns               map[string]bool              `json:"-"`
	Craft                   *CraftModel                  `json:"craft,omitempty"`
	LifeStudies             map[uint32]*LifeStudy        `json:"lifeStudies,omitempty"`
	LifeActions             *LifeActionSession           `json:"-"`
	GameplayLevel           *GameplayLevel               `json:"gameplayLevel,omitempty"`
	Fishing                 *FishingState                `json:"fishing,omitempty"`
	DungeonRun              *DungeonRun                  `json:"dungeonRun,omitempty"`
	TempPackSorted          bool                         `json:"tempPackSorted,omitempty"`
	WorldTemp               *WorldTempPack               `json:"worldTempPack,omitempty"`
	CraftSession            *CraftSession                `json:"-"`
	Abilities               map[uint32]uint32            `json:"abilities,omitempty"`
	PictorialMinimums       map[uint32]map[uint32]uint64 `json:"pictorialMinimums,omitempty"`
	PendingResourceKey      uint32                       `json:"pendingResourceKey,omitempty"`
	FashionBuffs            map[uint32]int64             `json:"fashionBuffs,omitempty"`
	FoodBuffs               map[int32]*FoodBuff          `json:"foodBuffs,omitempty"`
	SupplyBoxNextRewardTime int64                        `json:"supplyBoxNextRewardTime,omitempty"`
	Activities              *ActivityModel               `json:"activities,omitempty"`
	ActivityDirty           bool                         `json:"-"`
	BlessingTrees           map[uint32][]uint32          `json:"blessingTrees,omitempty"`
	MailClaimRevision       uint64                       `json:"mailClaimRevision,omitempty"`
}

// 将玩家状态重置成在线
func (s *Player) Init(conn ofnet.Conn, uuid string) {
	s.SchemaVersion = saveformat.Current
	s.MinWriterVersion = saveformat.Current
	s.Conn = conn
	s.Online = true
	s.NetFreeze = false
	s.LoginUUID = uuid
	s.CancelWorldRuns()
	s.LastSaveTime = time.Now()
}

func (s *Player) GetSeqId() uint32 {
	if s.Conn == nil {
		return 0
	}
	return s.Conn.GetSeqId()
}

func (s *Player) SetActiveTime() {
	s.ActiveTime = time.Now()
}

type saveResult struct {
	at  time.Time
	err error
}

func (s *Player) pollSave() {
	select {
	case done := <-s.pendingSave:
		s.pendingSave = nil
		s.SaveLock = false
		if done.err == nil {
			s.LastSaveTime = done.at
		}
	default:
	}
}

// 是否保存玩家数据

var (
	playerSaveIntervalTime = 5 * time.Minute
	playerCacheTime        = 5 * time.Minute
)

func (s *Player) IsSave() bool {
	s.pollSave()
	if s.ActiveTime.Before(s.LastSaveTime) || s.SaveLock {
		return false
	}
	if s.LastSaveTime.Add(playerSaveIntervalTime).After(time.Now()) {
		return false
	}
	return true
}

func (s *Player) IsOffline() bool {
	s.pollSave()
	if s.SaveLock {
		return false
	}
	if s.ActiveTime.Add(playerCacheTime).Before(time.Now()) && s.Online {
		return true
	}
	return false
}

func (s *Player) SavePlayer() error {
	return s.save(false)
}

// SavePlayerAndWait joins earlier writes before eviction or shutdown.
func (s *Player) SavePlayerAndWait() error { return s.save(true) }

func (s *Player) save(wait bool) error {
	at := time.Now()
	s.CheckpointVitalityClockAt(at)
	bin, err := sonic.Marshal(s)
	if err != nil {
		return err
	}
	userId := s.UserId
	var earned *GameplayLevel
	if s.GameplayLevel != nil {
		copy := *s.GameplayLevel
		earned = &copy
	}
	save := func() error {
		if earned != nil {
			return db.SaveGameplaySnapshot(userId, bin, earned.Level, earned.Exp)
		}
		return db.SaveOFGameBin(userId, bin)
	}
	if wait {
		err = db.PersistAndWait(userId, save)
		s.pendingSave = nil
		s.SaveLock = false
		if err == nil {
			s.LastSaveTime = at
		}
		return err
	}
	// The worker publishes only an acknowledgement. A newer queued snapshot
	// replaces the channel and cannot be acknowledged by an older write.
	done := make(chan saveResult, 1)
	s.pendingSave = done
	s.SaveLock = true
	db.Persist(userId, func() error { err := save(); done <- saveResult{at: at, err: err}; return err })
	return nil
}
