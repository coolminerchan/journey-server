package gdconf

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"gucooing/lolo/protocol/excel"
	"io"
	"os"
	"path/filepath"
	"sort"
)

type GiftBagRule struct {
	GiftID             uint32   `json:"gift_id"`
	Mode               string   `json:"mode"`
	Probability        string   `json:"probability"`
	FixedLifeWeaponIDs []uint32 `json:"fixed_life_weapon_ids,omitempty"`
}

type GiftBagRewardPolicy struct {
	Version             int32         `json:"version"`
	Source              string        `json:"source"`
	GiftTableSHA256     string        `json:"gift_table_sha256"`
	RewardTableSHA256   string        `json:"reward_table_sha256"`
	ItemTableSHA256     string        `json:"item_table_sha256"`
	FixedDuplicateSpec  string        `json:"fixed_duplicate_spec"`
	RandomDuplicateSpec string        `json:"random_duplicate_spec"`
	UnknownRandom       string        `json:"unknown_random"`
	NestedGift          string        `json:"nested_gift"` // one explicit manual ItemUse; purchases may open each resulting non-choice child
	EquipmentLevel      string        `json:"equipment_level"`
	Rules               []GiftBagRule `json:"rules"`
}

type GiftCandidate struct {
	Group int
	Row   *excel.RewardItemPoolGroupInfo
}

type GiftBagDefinition struct {
	Config     *excel.GiftBagConfigure
	Rule       GiftBagRule
	Candidates []GiftCandidate
	Problem    string
}

// Candidate identity includes the quantity band and ownership/level condition.
// Equal currency IDs with different quantities are different random outcomes.
func GiftCandidateKey(row *excel.RewardItemPoolGroupInfo) string {
	needs := append([]int32{}, row.NeedItems...)
	sort.Slice(needs, func(i, j int) bool { return needs[i] < needs[j] })
	return fmt.Sprintf("%d/%d/%d/%d/%d/%v", row.ItemID, row.ItemMinCount, row.ItemMaxCount, row.MinLevelLimit, row.MaxLevelLimit, needs)
}

func (g *GameConfig) loadGiftBags() error {
	g.GiftBags = map[uint32]*GiftBagDefinition{}
	raw, err := os.ReadFile(filepath.Join(g.configPath, "GiftBagRewardPolicy.json"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(raw) > 512*1024 {
		return fmt.Errorf("gift bag policy too large")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var policy GiftBagRewardPolicy
	if err = decoder.Decode(&policy); err != nil {
		return err
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF || policy.Version != 1 || policy.Source != "user-authorized/local" || policy.FixedDuplicateSpec != "once_per_inner" || policy.RandomDuplicateSpec != "once_per_candidate" || policy.UnknownRandom != "uniform_eligible_spec" || policy.NestedGift != "grant_child_only" || policy.EquipmentLevel != "current_player_level" || len(policy.Rules) == 0 || len(policy.Rules) > 1000 {
		return fmt.Errorf("invalid gift bag policy")
	}
	var giftRaw []byte
	for name, want := range map[string]string{"GiftBag.json": policy.GiftTableSHA256, "Reward.json": policy.RewardTableSHA256, "Item.json": policy.ItemTableSHA256} {
		body, e := os.ReadFile(filepath.Join(g.excelPath, name))
		if e != nil {
			return e
		}
		digest := sha256.Sum256(body)
		if len(want) != 64 || hex.EncodeToString(digest[:]) != want {
			return fmt.Errorf("gift policy table mismatch: %s", name)
		}
		if name == "GiftBag.json" {
			giftRaw = body
		}
	}
	var table excel.AllGiftBagDatas
	if err = json.Unmarshal(giftRaw, &table); err != nil {
		return err
	}
	rules := map[uint32]GiftBagRule{}
	for _, rule := range policy.Rules {
		if rule.GiftID == 0 || rules[rule.GiftID].GiftID != 0 || (rule.Mode != "fixed" && rule.Mode != "choice" && rule.Mode != "random_one") || (rule.Mode == "random_one" && rule.Probability != "local_uniform" && rule.Probability != "configured_equal_20") || (rule.Mode != "random_one" && rule.Probability != "not_random") {
			return fmt.Errorf("invalid gift binding %d", rule.GiftID)
		}
		rules[rule.GiftID] = rule
	}
	for _, row := range table.GetGiftBag().GetDatas() {
		id := uint32(row.ID)
		rule, ok := rules[id]
		if !ok {
			return fmt.Errorf("missing explicit gift binding %d", id)
		}
		delete(rules, id)
		definition := &GiftBagDefinition{Config: row, Rule: rule}
		g.GiftBags[id] = definition
		item := g.Excel.Item.ItemMap[id]
		if row.ID <= 0 || item == nil || item.NewBagItemTag != 1 || item.RelateID != row.ID || row.PlayerLv < 1 || row.UseItemID != 0 || row.UseItemCount != 0 || len(row.GiftBagGroup) == 0 || (row.NewSpecialGiftBag != 0 && row.NewSpecialGiftBag != 1) || (row.NewSpecialGiftBag == 1) != (rule.Mode == "choice") {
			definition.Problem = "unsupported gift item/type/cost binding"
			continue
		}
		seen := map[string]bool{}
		group := 0
		for _, binding := range row.GiftBagGroup {
			outer := g.Excel.Reward.Pools[uint32(binding.RewardPoolGroupID)]
			if outer == nil || len(outer.RewardPoolGroup) == 0 {
				definition.Problem = "missing gift reward pool"
				break
			}
			for _, part := range outer.RewardPoolGroup {
				group++
				inner := g.Excel.Reward.PoolItems[uint32(part.RewardPoolGroupID)]
				if inner == nil || len(inner.RewardItemPoolGroup) == 0 {
					definition.Problem = "missing gift item pool"
					break
				}
				for _, candidate := range inner.RewardItemPoolGroup {
					key := GiftCandidateKey(candidate)
					if rule.Mode == "fixed" {
						key = fmt.Sprintf("%d:%s", group, key)
					}
					if !seen[key] {
						seen[key] = true
						definition.Candidates = append(definition.Candidates, GiftCandidate{Group: group, Row: candidate})
					}
				}
			}
		}
		if len(definition.Candidates) == 0 || len(definition.Candidates) > 1000 {
			definition.Problem = "gift has no bounded reward candidates"
		}
		if rule.Probability == "configured_equal_20" && len(definition.Candidates) != 5 {
			definition.Problem = "explicit five-by-twenty-percent pool mismatch"
		}
		if len(rule.FixedLifeWeaponIDs) > 0 {
			bound := false
			for _, candidate := range definition.Candidates {
				if candidate.Row.ItemID == 1009002 {
					bound = true
				}
			}
			if id != 6027030 || rule.Mode != "fixed" || len(rule.FixedLifeWeaponIDs) != 1 || rule.FixedLifeWeaponIDs[0] != 1009002 || !bound {
				return fmt.Errorf("unverified fixed Life gift binding")
			}
			if !fixedGiftLifeWeaponAllowed(g, id, 1009002) {
				return fmt.Errorf("fixed Life gift qualification is incomplete")
			}
		}
	}
	if len(rules) > 0 {
		return fmt.Errorf("gift policy includes unknown definitions")
	}
	return nil
}

func GetGiftBag(id uint32) *GiftBagDefinition {
	if cc == nil {
		return nil
	}
	return cc.GiftBags[id]
}

func GetGiftBags() map[uint32]*GiftBagDefinition {
	if cc == nil {
		return nil
	}
	return cc.GiftBags
}

// This fixed, asset-verified Life vehicle has the existing WeaponInstance
// storage route. It is not a member of the random combat reward catalogue.
func FixedGiftLifeWeaponAllowed(giftID, weaponID uint32) bool {
	return fixedGiftLifeWeaponAllowed(cc, giftID, weaponID)
}

func fixedGiftLifeWeaponAllowed(c *GameConfig, giftID, weaponID uint32) bool {
	if c == nil || giftID != 6027030 || weaponID != 1009002 || c.WeaponRewards == nil || c.Excel == nil || c.Excel.Weapon == nil || c.Excel.Item == nil {
		return false
	}
	def := c.GiftBags[giftID]
	if def == nil || def.Rule.Mode != "fixed" {
		return false
	}
	bound := false
	for _, id := range def.Rule.FixedLifeWeaponIDs {
		if id == weaponID {
			bound = true
		}
	}
	if !bound {
		return false
	}
	weapon := c.Excel.Weapon.WeaponAllMap[weaponID]
	item := c.Excel.Item.ItemMap[weaponID]
	if weapon == nil || weapon.WeaponInfo == nil || weapon.WeaponInfo.ItemID != int32(weaponID) || weapon.WeaponInfo.NewWeaponSystemType != 6 || weapon.WeaponInfo.NewWeaponType != 21 || weapon.PropertyGroup[1] == nil || item == nil || item.NewBagItemTag != 2 {
		return false
	}
	if weapon.PropertyGroup[1].MinLevel < 1 || weapon.PropertyGroup[1].MaxLevel < weapon.PropertyGroup[1].MinLevel {
		return false
	}
	evidence, ok := c.WeaponRewards.Templates[weaponID]
	if !ok || evidence.WeaponID != weaponID || !evidence.Canonical || evidence.NormalCombat || evidence.Eligible || !evidence.Name || !evidence.Description || !evidence.Icon || !evidence.Model {
		return false
	}
	for _, reason := range evidence.Reasons {
		if reason != "normal_combat" {
			return false
		}
	}
	return true
}
