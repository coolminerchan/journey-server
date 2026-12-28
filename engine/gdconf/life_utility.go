package gdconf

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type FoodEffect struct {
	ID, BuffID                                   uint32
	FoodEffectTypeParam                          int64
	NewCookFoodAffectType, NewCookFoodEffectType int32
}
type MultiplayerAction struct {
	ID                                         uint32
	PlayerNumber                               int32
	StarterPlayActionID, RequesterPlayActionID uint32
	IntimacyLimit                              int32
	RequesterPlayDistance                      float64
}
type LifeUtilityConfig struct {
	ActionMultiplayer  map[uint32]uint32
	Multiplayer        map[uint32]MultiplayerAction
	MultiplayerRange   float64
	MultiplayerTimeout int64
	Actions            map[uint32]bool // client-listable Expression action ID -> can be studied
	BasicActions       map[uint32]bool
	InteractionItems   map[uint32]uint32
	Foods              map[uint32]*FoodEffect
	FireSeconds        map[uint32]int64
	FireRadius         float64
	Likes              uint32
}

func (g *GameConfig) loadLifeUtility() {
	c := &LifeUtilityConfig{Foods: map[uint32]*FoodEffect{}, FireSeconds: map[uint32]int64{}, FireRadius: 5, Likes: 10}
	raw, err := os.ReadFile(filepath.Join(g.excelPath, "Cooking.json"))
	if err != nil {
		panic(err)
	}
	var table struct{ CookAffect struct{ Datas []*FoodEffect } }
	if err = json.Unmarshal(raw, &table); err != nil {
		panic(err)
	}
	for _, r := range table.CookAffect.Datas {
		c.Foods[r.ID] = r
	}
	if row := g.Excel.GlobalConfig.GlobalConfigKey["Life_Cooking_Fire_Radius"]; row != nil && len(row.Values) > 0 {
		if n, e := strconv.ParseFloat(row.Values[0], 64); e == nil && n > 0 && n <= 100 {
			c.FireRadius = n
		}
	}
	if row := g.Excel.GlobalConfig.GlobalConfigKey["HomeLikesNum"]; row != nil && len(row.Values) > 0 {
		if n, e := strconv.ParseUint(row.Values[0], 10, 32); e == nil && n <= 1000 {
			c.Likes = uint32(n)
		}
	}
	if row := g.Excel.GlobalConfig.GlobalConfigKey["BonfireTime"]; row != nil {
		for _, v := range row.Values {
			pair := strings.Split(v, ":")
			if len(pair) != 2 {
				continue
			}
			id, e := strconv.ParseUint(pair[0], 10, 32)
			seconds, e2 := strconv.ParseInt(pair[1], 10, 64)
			if e == nil && e2 == nil && seconds > 0 && seconds <= 86400 {
				c.FireSeconds[uint32(id)] = seconds
			}
		}
	}
	g.LifeUtility = c
	c.Actions = map[uint32]bool{}
	c.InteractionItems = map[uint32]uint32{}
	c.BasicActions = map[uint32]bool{}
	var expressions struct {
		MultiplayerExpression struct{ Datas []MultiplayerAction }
		Expression            struct {
			Datas []struct {
				ExpressionGroupInfo []struct {
					ActionID           uint32
					NeedItemID         uint32
					IsShow, IsStudy    bool
					AchieveConditionID uint32
					MultiplayerID      uint32
				}
			}
		}
	}
	raw, err = os.ReadFile(filepath.Join(g.excelPath, "Expression.json"))
	if err != nil {
		panic(err)
	}
	if err = json.Unmarshal(raw, &expressions); err != nil {
		panic(err)
	}
	// ActionInfo contains animation resources, including non-player animations.
	// Only Expression entries that the client can list may be granted by the
	// local all-actions rule, and their referenced animation must exist.
	var animations struct {
		ActionInfo struct{ Datas []struct{ ID uint32 } }
	}
	raw, err = os.ReadFile(filepath.Join(g.excelPath, "Action.json"))
	if err != nil {
		panic(err)
	}
	if err = json.Unmarshal(raw, &animations); err != nil {
		panic(err)
	}
	validActions := map[uint32]bool{}
	for _, row := range animations.ActionInfo.Datas {
		if row.ID > 0 {
			validActions[row.ID] = true
		}
	}
	c.ActionMultiplayer = map[uint32]uint32{}
	c.Multiplayer = map[uint32]MultiplayerAction{}
	c.MultiplayerRange = 2
	c.MultiplayerTimeout = 60
	for _, v := range expressions.MultiplayerExpression.Datas {
		c.Multiplayer[v.ID] = v
	}
	for _, entry := range []struct {
		key string
		out *float64
	}{{"MultiplayerExpressionRange", &c.MultiplayerRange}} {
		if row := g.Excel.GlobalConfig.GlobalConfigKey[entry.key]; row != nil && len(row.Values) > 0 {
			if n, e := strconv.ParseFloat(row.Values[0], 64); e == nil && n > 0 {
				*entry.out = n
			}
		}
	}
	if row := g.Excel.GlobalConfig.GlobalConfigKey["MultiplayerExpressionTimeout"]; row != nil && len(row.Values) > 0 {
		if n, e := strconv.ParseInt(row.Values[0], 10, 64); e == nil && n > 0 && n < 3600 {
			c.MultiplayerTimeout = n
		}
	}
	for _, row := range expressions.Expression.Datas {
		for _, v := range row.ExpressionGroupInfo {
			if (v.IsShow || v.AchieveConditionID > 0) && validActions[v.ActionID] {
				if v.MultiplayerID > 0 {
					c.ActionMultiplayer[v.ActionID] = v.MultiplayerID
				}
				c.Actions[v.ActionID] = c.Actions[v.ActionID] || v.IsStudy
				if v.NeedItemID > 0 {
					c.InteractionItems[v.ActionID] = v.NeedItemID
				}
				if v.AchieveConditionID == 0 && !v.IsStudy {
					c.BasicActions[v.ActionID] = true
				}
			}
		}
	}
}
func GetLifeUtilityConfig() *LifeUtilityConfig {
	if cc == nil {
		return nil
	}
	return cc.LifeUtility
}
