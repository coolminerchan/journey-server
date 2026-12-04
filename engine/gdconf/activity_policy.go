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
