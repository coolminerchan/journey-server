package gdconf

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"io"
	"os"
	"sync/atomic"
)

type activityPolicyState struct {
	Path   string
	Digest [32]byte
	Policy *ActivityPolicy
}

var liveActivityPolicy atomic.Pointer[activityPolicyState]

func GetActivityCatalog() *ActivityCatalog {
	if cc == nil {
		return nil
	}
	return cc.Activities
}
func GetActivityPolicy() *ActivityPolicy {
	if p := liveActivityPolicy.Load(); p != nil {
		return p.Policy
	}
	return GetActivityCatalog().DefaultPolicy()
}

// The owner may reopen this exact historical family in the existing GUI.
// This only authorizes its known resource windows; costs, rewards, inventory
// requirements and all other resource windows remain independently validated.
func HotpotActivityEnabled() bool {
	return hotpotActivityEnabled(GetActivityCatalog(), GetActivityPolicy())
}

func hotpotActivityEnabled(c *ActivityCatalog, p *ActivityPolicy) bool {
	if c == nil || p == nil || p.SceneActivity != 5089 {
		return false
	}
	r, ok := c.Instances[5089]
	return ok && r.Template() == 5089 && c.ActivitySupported(r)
}

// HotpotMaterialsEnabled is limited to the two editions' shared cooking,
// token exchange and store. It never authorizes a dungeon reward.
func HotpotMaterialsEnabled() bool {
	return hotpotMaterialsEnabled(GetActivityCatalog(), GetActivityPolicy())
}

func hotpotMaterialsEnabled(c *ActivityCatalog, p *ActivityPolicy) bool {
	if hotpotActivityEnabled(c, p) {
		return true
	}
	if c == nil || p == nil || p.SceneActivity != 4004 {
		return false
	}
	row, ok := c.Instances[4004]
	if !ok || row.ID != 4004 || row.ActivityID != 4004 || row.NewActivityType != 4 || !c.ActivitySupported(row) {
		return false
	}
	cfg := c.Regulars[row.ID]
	if cfg.ID != 4004 || cfg.DailyPoolID != 40041 || cfg.RandomPoolID != 40042 || cfg.PoolID != 40043 {
		return false
	}
	// Every collection milestone of the first edition requires token 6030.
	// Refuse an incomplete/changed event rather than unlocking a generic shop.
	stages := c.RegularPools[cfg.PoolID].ActivityRegularPoolItem
	if len(stages) != 10 {
		return false
	}
	for i, quest := range stages {
		a := c.AchieveRules[quest.AchieveID]
		if quest.AchieveID != 80400451+uint32(i) || a.NewAchieveCondition != 2 || a.CountParam != 10*int32(i+1) || len(a.Param) != 1 || a.Param[0] != 6030 {
			return false
		}
	}
	return true
}

func ReloadActivityPolicy(path string, c *ActivityCatalog) (bool, error) {
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		raw = []byte(`{"version":1,"premium_free":true}`)
	} else if err != nil {
		return false, err
	}
	if len(raw) > 128<<10 {
		return false, os.ErrInvalid
	}
	hash := sha256.Sum256(raw)
	if old := liveActivityPolicy.Load(); old != nil && old.Path == path && old.Digest == hash {
		return false, nil
	}
	p := c.DefaultPolicy()
	p.ShopCalendarVersion = 0
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(p); err != nil {
		return false, err
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return false, os.ErrInvalid
	}
	if (p.BossRushSeasonOverride != 0 || p.BattlePassMode == "new_season" && p.BattlePassStart == 0) && p.ChangedAt == 0 {
		st, e := os.Stat(path)
		if e != nil {
			return false, e
		}
		p.ChangedAt = st.ModTime().Unix()
	}
	c.MigrateOperatingShopPolicy(p)
	if err = c.ValidateStoredPolicy(p); err != nil {
		return false, err
	}
	liveActivityPolicy.Store(&activityPolicyState{Path: path, Digest: hash, Policy: p})
	return true, nil
}
