package gdconf

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
)

// Public world choices contain no player data or executable instructions.
type ClientWorldPolicy struct {
	Version          uint32   `json:"version"`
	SceneTheme       uint32   `json:"scene_theme"`
	SceneThemeAsset  string   `json:"scene_theme_asset"`
	AllBlessingTrees bool     `json:"all_blessing_trees"`
	BlessingTrees    []uint32 `json:"blessing_trees"`
	SceneThemeIDs    []uint32 `json:"scene_theme_ids"`
	Revision         string   `json:"revision"`
}

const ActivityCalendarCapability = "activity-calendar-v2"
const ActivityCalendarV3Capability = "activity-calendar-v3"
const ShopCalendarMediaType = "application/vnd.journey.shop-calendar+json"

type ClientShopCalendar struct {
	ClientWorldPolicyV3
	ShopCalendarSHA256 string `json:"shop_calendar_sha256"`
}

func WorldShopCalendar(c *ActivityCatalog, p *ActivityPolicy) ClientShopCalendar {
	out := ClientShopCalendar{ClientWorldPolicyV3: WorldPolicyV3(c, p)}
	out.Version = 4
	if len(activeOperatingShops(c, p)) == len(operatingShops) {
		sum := sha256.Sum256(historicalShopJSON)
		out.ShopCalendarSHA256 = hex.EncodeToString(sum[:])
	}
	out.Revision = ""
	raw, _ := json.Marshal(out)
	sum := sha256.Sum256(raw)
	out.Revision = hex.EncodeToString(sum[:])
	return out
}

func activeOperatingShops(c *ActivityCatalog, p *ActivityPolicy) []uint32 {
	ids := []uint32{}
	for _, link := range operatingShops {
		if HistoricalShopManaged(link.shop) && operatingShopEnabled(c, p, link.shop) {
			ids = append(ids, link.shop)
		}
	}
	return ids
}

type ClientShopCalendarV5 struct {
	ClientShopCalendar
	ShopCalendarIDs []uint32 `json:"shop_calendar_ids"`
}

func WorldShopCalendarV5(c *ActivityCatalog, p *ActivityPolicy) ClientShopCalendarV5 {
	out := ClientShopCalendarV5{ClientShopCalendar: ClientShopCalendar{ClientWorldPolicyV3: WorldPolicyV3(c, p)}, ShopCalendarIDs: activeOperatingShops(c, p)}
	out.Version = 5
	if cc != nil && cc.historicalShops != nil {
		sum := sha256.Sum256(historicalShopJSON)
		out.ShopCalendarSHA256 = hex.EncodeToString(sum[:])
	}
	out.Revision = ""
	raw, _ := json.Marshal(out)
	sum := sha256.Sum256(raw)
	out.Revision = hex.EncodeToString(sum[:])
	return out
}

// A negotiated public capability. Fixed identifiers contain no account or
// server credential data and cannot instruct a client to open arbitrary rows.
type ClientActivityCalendar struct {
	ActivityID uint32   `json:"activity_id"`
	NPCIDs     []uint32 `json:"npc_ids"`
	CookingIDs []uint32 `json:"cooking_ids"`
}

type ClientWorldPolicyV2 struct {
	ClientWorldPolicy
	ActivityCalendar ClientActivityCalendar `json:"activity_calendar"`
}

type ClientWorldPolicyV3 = ClientWorldPolicyV2

// V3 adds the two actual pot-exchange NPCs. A separate capability preserves
// existing strict v2 clients and their original single-NPC calendar bytes.
func WorldPolicyV3(c *ActivityCatalog, p *ActivityPolicy) ClientWorldPolicyV3 {
	out := WorldPolicyV2(c, p)
	out.Version = 3
	if out.ActivityCalendar.ActivityID == 5089 {
		out.ActivityCalendar.NPCIDs = []uint32{10231, 10232, 10233}
	}
	out.Revision = ""
	raw, _ := json.Marshal(out)
	hash := sha256.Sum256(raw)
	out.Revision = hex.EncodeToString(hash[:])
	return out
}

func WorldPolicyV2(c *ActivityCatalog, p *ActivityPolicy) ClientWorldPolicyV2 {
	out := ClientWorldPolicyV2{ClientWorldPolicy: WorldPolicy(c, p), ActivityCalendar: ClientActivityCalendar{NPCIDs: []uint32{}, CookingIDs: []uint32{}}}
	out.Version = 2
	// Keep the existing client resource selector. The actual edition,
	// its task ledgers and the 5089-only local chest stay independent.
	if hotpotMaterialsEnabled(c, p) {
		out.ActivityCalendar.ActivityID = 5089
		out.ActivityCalendar.NPCIDs = []uint32{10231}
		out.ActivityCalendar.CookingIDs = []uint32{6029}
	}
	// The v1 function and bytes remain untouched. The negotiated revision covers
	// its own version and calendar, with the same empty-revision hash convention.
	out.Revision = ""
	raw, _ := json.Marshal(out)
	hash := sha256.Sum256(raw)
	out.Revision = hex.EncodeToString(hash[:])
	return out
}

func WorldPolicy(c *ActivityCatalog, p *ActivityPolicy) ClientWorldPolicy {
	out := ClientWorldPolicy{Version: 1, SceneTheme: p.SceneTheme, AllBlessingTrees: p.AllBlessingTrees, BlessingTrees: []uint32{}, SceneThemeIDs: []uint32{}}
	if c != nil {
		if theme, ok := c.SceneThemes[p.SceneTheme]; ok && p.SceneTheme != 0 {
			out.SceneThemeAsset = theme.AssetPath
		}
		for id := range c.BlessTrees {
			out.BlessingTrees = append(out.BlessingTrees, id)
		}
		for id := range c.SceneThemes {
			out.SceneThemeIDs = append(out.SceneThemeIDs, id)
		}
	}
	sort.Slice(out.BlessingTrees, func(i, j int) bool { return out.BlessingTrees[i] < out.BlessingTrees[j] })
	sort.Slice(out.SceneThemeIDs, func(i, j int) bool { return out.SceneThemeIDs[i] < out.SceneThemeIDs[j] })
	raw, _ := json.Marshal(out)
	hash := sha256.Sum256(raw)
	out.Revision = hex.EncodeToString(hash[:])
	return out
}
