package gdconf

import (
	"encoding/json"
	"fmt"
	"gucooing/lolo/protocol/excel"
	"os"
	"path/filepath"
)

type RestaurantConfig struct {
	Bags       map[uint32]uint32
	Stages     map[uint32]*excel.RestaurantDungeonConfigure
	Next       map[uint32]uint32
	Root, Coin uint32
	Foods      map[uint32]*excel.RestaurantGameFoodGroupInfos
	Pools      map[uint32]*excel.RestaurantRandomPoolConfigure
	Quests     map[uint32]*excel.RestaurantGameQuestGroupInfo
}

func loadRestaurants(dir string) (map[uint32]*RestaurantConfig, error) {
	raw, e := os.ReadFile(filepath.Join(dir, "RestaurantGame.json"))
	if os.IsNotExist(e) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	var sheets excel.AllRestaurantGameDatas
	if e = json.Unmarshal(raw, &sheets); e != nil {
		return nil, e
	}
	stages := map[uint32]*excel.RestaurantDungeonConfigure{}
	for _, v := range sheets.GetRestaurantDungeon().GetDatas() {
		if v != nil {
			stages[uint32(v.ID)] = v
		}
	}
	configs := map[uint32]*RestaurantConfig{}
	for _, theme := range sheets.GetRestaurantGameQuest().GetDatas() {
		c := &RestaurantConfig{Bags: map[uint32]uint32{}, Foods: map[uint32]*excel.RestaurantGameFoodGroupInfos{}, Pools: map[uint32]*excel.RestaurantRandomPoolConfigure{}, Quests: map[uint32]*excel.RestaurantGameQuestGroupInfo{}, Stages: map[uint32]*excel.RestaurantDungeonConfigure{}, Next: map[uint32]uint32{}}
		for _, q := range theme.RestaurantGameQuestGroupInfo {
			if q.GameQuestID <= 0 || q.GameCoinID <= 0 || c.Coin != 0 && c.Coin != uint32(q.GameCoinID) {
				return nil, fmt.Errorf("invalid restaurant quest %d", q.GameQuestID)
			}
			c.Coin = uint32(q.GameCoinID)
			c.Quests[uint32(q.GameQuestID)] = q
			if q.NewRestaurantGameQuestType == 0 {
				stage := stages[uint32(q.Param)]
				if stage == nil || len(stage.RestaurantDungeonGroupInfo) == 0 {
					return nil, fmt.Errorf("invalid restaurant stage %d", q.Param)
				}
				c.Stages[uint32(stage.ID)] = stage
				if stage.UnlockDungeonID == 0 {
					c.Root = uint32(stage.ID)
				} else {
					c.Next[uint32(stage.UnlockDungeonID)] = uint32(stage.ID)
				}
			}
		}
		configs[uint32(theme.ID)] = c
	}
	for _, row := range sheets.GetRestaurantDeskBag().GetDatas() {
		if c := configs[uint32(row.ID)]; c != nil {
			for _, b := range row.RestaurantDeskBagGroupInfo {
				c.Bags[uint32(b.BagID)] = uint32(b.UnlockDungonID)
			}
		}
	}
	for _, row := range sheets.GetRestaurantGameFood().GetDatas() {
		if c := configs[uint32(row.ID)]; c != nil {
			for _, f := range row.RestaurantGameFoodGroupInfo {
				if f.FoodID <= 0 || f.RecyclingPriceMin < 0 || f.RecyclingPriceMax < f.RecyclingPriceMin {
					return nil, fmt.Errorf("invalid restaurant food %d", f.FoodID)
				}
				c.Foods[uint32(f.FoodID)] = f
			}
		}
	}
	for _, v := range sheets.GetRestaurantRandomPool().GetDatas() {
		if c := configs[uint32(v.ActivityID)]; c != nil {
			if v.RateMin < 1 || v.RateMax < v.RateMin || len(v.RestaurantRandomPoolGroupInfo) == 0 {
				return nil, fmt.Errorf("invalid restaurant pool %d", v.ID)
			}
			for _, entry := range v.RestaurantRandomPoolGroupInfo {
				if c.Foods[uint32(entry.FoodId)] == nil {
					return nil, fmt.Errorf("unknown restaurant food %d", entry.FoodId)
				}
			}
			c.Pools[uint32(v.ID)] = v
		}
	}
	for id, c := range configs {
		if c.Root == 0 || len(c.Bags) == 0 || len(c.Pools) == 0 {
			return nil, fmt.Errorf("incomplete restaurant %d", id)
		}
	}
	return configs, nil
}
