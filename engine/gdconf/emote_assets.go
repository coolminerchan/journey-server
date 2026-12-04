package gdconf

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

type EmoteAssetQualification struct {
	Version                  uint32            `json:"version"`
	Source                   string            `json:"source"`
	ResourceVersion          string            `json:"resource_version"`
	ManifestSHA256           string            `json:"manifest_sha256"`
	TableSHA256              map[string]string `json:"table_sha256"`
	ChatDefaultIDs           []uint32          `json:"chat_default_ids"`
	ActionDefaultIDs         []uint32          `json:"action_default_ids"`
	ActionExternalUnknownIDs []uint32          `json:"action_external_unknown_ids"`
	chat                     map[uint32]bool
	actions                  map[uint32]bool
}

func (g *GameConfig) loadEmoteAssets() error {
	raw, err := os.ReadFile(filepath.Join(g.configPath, "EmoteAssetQualification.json"))
	if os.IsNotExist(err) {
		return nil // No new default grants without the matching asset evidence.
	}
	if err != nil {
		return err
	}
	if len(raw) > 65536 {
		return fmt.Errorf("emote asset qualification too large")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var policy EmoteAssetQualification
	if err = decoder.Decode(&policy); err != nil {
		return err
	}
	var extra any
	manifest, err := hex.DecodeString(policy.ManifestSHA256)
	if decoder.Decode(&extra) != io.EOF || policy.Version != 1 || policy.Source != "client-asset-evidence/local-defaults" || len(policy.ResourceVersion) == 0 || len(policy.ResourceVersion) > 128 || err != nil || len(manifest) != 32 || len(policy.TableSHA256) != 4 {
		return fmt.Errorf("invalid emote asset qualification")
	}
	for _, name := range []string{"Chat.json", "Action.json", "Expression.json", "UI.json"} {
		body, err := os.ReadFile(filepath.Join(g.excelPath, name))
		if err != nil {
			return err
		}
		sum := sha256.Sum256(body)
		if hex.EncodeToString(sum[:]) != policy.TableSHA256[name] {
			return fmt.Errorf("emote asset table mismatch: %s", name)
		}
	}
	policy.chat, policy.actions = map[uint32]bool{}, map[uint32]bool{}
	if len(policy.ChatDefaultIDs) == 0 || len(policy.ChatDefaultIDs) > 1000 || len(policy.ActionDefaultIDs) == 0 || len(policy.ActionDefaultIDs) > 1000 {
		return fmt.Errorf("invalid emote qualification counts")
	}
	for _, id := range policy.ChatDefaultIDs {
		row := g.Excel.Chat.ChatEmotionMap[int32(id)]
		if id == 0 || policy.chat[id] || row == nil || !row.IsShow && row.AchieveConditionID <= 0 {
			return fmt.Errorf("invalid default chat qualification %d", id)
		}
		policy.chat[id] = true
	}
	for _, id := range policy.ActionDefaultIDs {
		if _, found := g.LifeUtility.Actions[id]; id == 0 || policy.actions[id] || !found {
			return fmt.Errorf("invalid default action qualification %d", id)
		}
		policy.actions[id] = true
	}
	unknown := map[uint32]bool{}
	for _, id := range policy.ActionExternalUnknownIDs {
		if !policy.actions[id] || unknown[id] {
			return fmt.Errorf("invalid external animation qualification %d", id)
		}
		unknown[id] = true
	}
	g.EmoteAssets = &policy
	return nil
}

func DefaultChatEmotionAllowed(id uint32) bool {
	return cc != nil && cc.EmoteAssets != nil && cc.EmoteAssets.chat[id]
}

func DefaultActionAllowed(id uint32) bool {
	return cc != nil && cc.EmoteAssets != nil && cc.EmoteAssets.actions[id]
}

func GetEmoteAssetQualification() *EmoteAssetQualification {
	if cc == nil {
		return nil
	}
	return cc.EmoteAssets
}
