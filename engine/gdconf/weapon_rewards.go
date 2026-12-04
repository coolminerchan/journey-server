package gdconf

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/protocol/proto"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// This switch affects newly generated gameplay rewards, not imported/owned gear.
// The default is fail-closed. An explicit false disables only client-asset
// checks; valid combat system/type and template identity remain mandatory.
// It never edits item factories, inventories or captured evidence.
type WeaponRewardPolicy struct {
	Enabled bool `json:"enabled"`
}

type WeaponRewardClient struct {
	SDKLayout       string `json:"sdk_layout"`
	ProgramVersion  string `json:"program_version"`
	ResourceVersion string `json:"resource_version"`
	EvidenceSHA256  string `json:"evidence_sha256"`
}

type WeaponRewardEvidence struct {
	WeaponID     uint32   `json:"weapon_id"`
	Canonical    bool     `json:"canonical"`
	NormalCombat bool     `json:"normal_combat"`
	Name         bool     `json:"name"`
	Description  bool     `json:"description"`
	Icon         bool     `json:"icon"`
	Model        bool     `json:"model"`
	Eligible     bool     `json:"eligible"`
	Reasons      []string `json:"reasons"`
}

// The allowlist is derived from verified client text and actual asset entries,
// rather than the mere presence of an AssetFullName in the server tables.
type WeaponRewardEligibility struct {
	Version           uint32                          `json:"version"`
	ItemTableSHA256   string                          `json:"item_table_sha256"`
	WeaponTableSHA256 string                          `json:"weapon_table_sha256"`
	Clients           []WeaponRewardClient            `json:"clients"`
	Templates         map[uint32]WeaponRewardEvidence `json:"templates"`
}

func tableSHA256(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:]), nil
}

func (g *GameConfig) loadWeaponRewardEligibility() error {
	if !g.Gameplay.WeaponRewardPolicy.Enabled {
		return nil
	}
	// Evidence belongs to the immutable component resources, not each world's
	// mutable data directory. Existing saves pick up a component update safely.
	path := filepath.Join(g.configPath, "WeaponRewardEligibility.json")
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		log.App.Warn("WeaponRewardEligibility.json missing: new weapon rewards are disabled until client evidence is supplied")
		return nil
	}
	if err != nil {
		return err
	}
	var evidence WeaponRewardEligibility
	decoder := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf})))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&evidence); err != nil {
		return fmt.Errorf("weapon reward evidence: %w", err)
	}
	if err = decoder.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("weapon reward evidence has trailing JSON")
	}
	if evidence.Version != 1 || len(evidence.Clients) == 0 || len(evidence.Templates) == 0 {
		return fmt.Errorf("weapon reward evidence is empty or unsupported")
	}
	for _, client := range evidence.Clients {
		digest, decodeErr := hex.DecodeString(client.EvidenceSHA256)
		if client.SDKLayout == "" || client.ProgramVersion == "" || client.ResourceVersion == "" || decodeErr != nil || len(digest) != sha256.Size {
			return fmt.Errorf("weapon reward evidence has invalid client provenance")
		}
	}
	for name, expected := range map[string]string{"Item.json": evidence.ItemTableSHA256, "Weapon.json": evidence.WeaponTableSHA256} {
		actual, err := tableSHA256(filepath.Join(g.excelPath, name))
		if err != nil {
			return err
		}
		if actual != expected {
			return fmt.Errorf("weapon reward evidence does not match %s", name)
		}
	}
	g.WeaponRewards = &evidence
	return nil
}

func combatWeaponType(system, kind int32) bool {
	switch system {
	case 1:
		return kind == 1 || kind == 3 || kind == 10
	case 2:
		return kind == 0 || kind == 11
	case 3:
		return kind == 9 || kind == 12 || kind == 16
	case 4:
		return kind == 2 || kind == 14 || kind == 17
	}
	return false
}

// WeaponRewardAllowed is shared by random pools and fixed reward preparation.
// It never edits an inventory or removes an already owned instance.
func WeaponRewardAllowed(id uint32) (bool, string) {

	if cc == nil || cc.Excel == nil || cc.Excel.Item == nil || cc.Excel.Weapon == nil {
		return false, "weapon reward configuration not loaded"
	}
	item := GetItemConfigure(id)
	weapon := GetWeaponAllInfo(id)
	if item == nil || item.NewBagItemTag != int32(proto.EBagItemTag_EBagItemTag_Weapon) || weapon == nil || weapon.WeaponInfo == nil || uint32(weapon.WeaponInfo.ItemID) != id {
		return false, "not a supported weapon template"
	}
	if !combatWeaponType(weapon.WeaponInfo.NewWeaponSystemType, weapon.WeaponInfo.NewWeaponType) {
		return false, "not a supported combat weapon system/type"
	}
	if !GetGameplayRules().WeaponRewardPolicy.Enabled {
		return true, "asset qualification explicitly disabled; protocol combat type remains enforced"
	}
	if weapon.PropertyGroup[1] == nil {
		return false, "reward property group 1 missing"
	}
	if cc.WeaponRewards == nil {
		return false, "client weapon eligibility evidence missing"
	}
	evidence, ok := cc.WeaponRewards.Templates[id]
	if !ok {
		return false, "weapon has no verified client evidence"
	}
	if evidence.WeaponID != id || !evidence.Canonical || !evidence.NormalCombat || !evidence.Eligible || !evidence.Name || !evidence.Description || !evidence.Icon || !evidence.Model {
		return false, "client eligibility/name/description/icon/model not all verified: " + strings.Join(evidence.Reasons, "; ")
	}
	return true, ""
}
