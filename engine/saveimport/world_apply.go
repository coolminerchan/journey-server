package saveimport

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"gucooing/lolo/game/model"
	"os"
	"path/filepath"
	"slices"
	"time"
)

func ApplyWorld(p *Plan, database, instance, digest string) (any, error) {
	if p.SHA256 != digest || digest == "" {
		return nil, errors.New("备份已变化，请重新预览")
	}
	if e := p.validateBlessingTreeEvidence(database, instance); e != nil {
		return nil, e
	}
	if e := p.validateManualAbyss(database, instance); e != nil {
		return nil, e
	}
	if e := p.validateDailyTaskArchive(database, instance); e != nil {
		return nil, e
	}
	if (!p.BlessingTreeOnly && !p.ShopHistoryOnly && !(p.ProgressOnly && p.Counts["daily_task_archive_slots"] > 0) && (p.Player.Progress == nil || p.Player.Progress.World == nil)) || (p.Counts["nebula_pages"]+p.Counts["global_collected_ids"]+p.Counts["scenic_and_battle_flags"]+p.Counts["timed_challenges"]+p.Counts["world_riddles"]+p.Counts["world_level_snapshots"]+p.Counts["global_achievement_groups"]+p.Counts["poster_illustrations"]+p.Counts["abyss_snapshots"]+p.Counts["gacha_snapshots"]+p.Counts["manual_abyss_stages"]+p.Counts["blessing_tree_nodes"]+p.Counts["shop_purchase_grids"]+p.Counts["daily_task_archive_slots"] == 0) {
		return nil, errors.New("这份账号包没有可补充的星云树、探索或世界等级证据")
	}
	if e := checkOffline(database, instance); e != nil {
		return nil, e
	}
	release, e := LockDatabase(database)
	if e != nil {
		return nil, e
	}
	defer release()
	if receipt, lookupErr := p.existingReceipt(database); lookupErr != nil || receipt != nil {
		return receipt, lookupErr
	}
	storage, e := openDB(database, "rw")
	if e != nil {
		return nil, e
	}
	defer storage.Close()
	var id uint32
	if e = storage.QueryRow("SELECT user_id FROM of_user WHERE sdk_uid=?", p.UID).Scan(&id); e != nil {
		return nil, errors.New("请先导入这个 UID 的账号存档")
	}
	backup := filepath.Join(filepath.Dir(database), "world-history-backups", time.Now().UTC().Format("20060102-150405.000000000"))
	if e = os.MkdirAll(backup, 0700); e != nil {
		return nil, e
	}
	dbcopy := filepath.Join(backup, "before-world-history.db")
	if _, e = storage.Exec("VACUUM INTO ?", dbcopy); e != nil {
		return nil, e
	}
	if e = copyExclusive(p.SourcePath, filepath.Join(backup, "source-account.zip")); e != nil {
		return nil, e
	}
	archive, e := ReadArchive(filepath.Join(backup, "source-account.zip"))
	if e != nil {
		return nil, e
	}
	if archive.Digest != digest {
		return nil, errors.New("探索历史来源在补充过程中变化")
	}
	tx, e := storage.Begin()
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	var packed []byte
	if e = tx.QueryRow("SELECT bin_data FROM of_game WHERE user_id=?", id).Scan(&packed); e != nil {
		return nil, e
	}
	raw, e := decompress(packed)
	if e != nil {
		return nil, e
	}
	var current model.Player
	if e = json.Unmarshal(raw, &current); e != nil {
		return nil, e
	}
	if current.Progress == nil || current.Progress.SourceUID != p.UID || current.Progress.SourcePlayerID != p.PlayerID {
		return nil, errors.New("探索历史与目标存档身份不一致")
	}
	achievementBefore := importAchievementSummary(&current)
	preserveCurrentGacha := false
	if p.ProgressOnly && current.GameplayProgress != nil && current.Gacha != nil && p.Player.GameplayProgress != nil {
		key := p.SHA256 + ":progress-evidence.json"
		marker := p.Player.GameplayProgress.Sources[key]
		preserveCurrentGacha = marker != "" && current.GameplayProgress.Sources[key] == marker
	}
	if !p.ProgressOnly {
		current.MergeWorldHistory(p.Player)
	}
	if !p.BlessingTreeOnly && !p.ShopHistoryOnly {
		current.MergeGameplayProgress(p.Player)
	}
	current.MergeShopHistory(p.Player)
	addedTreeNodes := 0
	if p.BlessingTreeOnly {
		if current.BlessingTrees == nil {
			current.BlessingTrees = map[uint32][]uint32{}
		}
		for id, nodes := range p.Player.BlessingTrees {
			for _, node := range nodes {
				if !slices.Contains(current.BlessingTrees[id], node) {
					current.BlessingTrees[id] = append(current.BlessingTrees[id], node)
					addedTreeNodes++
				}
			}
		}
	}
	var object map[string]json.RawMessage
	json.Unmarshal(raw, &object)
	if p.Player.Shop != nil && len(p.Player.Shop.PurchaseSources) > 0 {
		body, _ := json.Marshal(current.Shop.PurchaseSources)
		old := object["shop"]
		if len(old) == 0 || string(old) == "null" {
			old = json.RawMessage(`{}`)
		}
		object["shop"], e = patchJSONModules(old, map[string]json.RawMessage{"purchaseSources": body})
		if e != nil {
			return nil, e
		}
	}
	if p.Player.GameplayProgress != nil {
		object["gameplayProgress"], _ = json.Marshal(current.GameplayProgress)
		if !preserveCurrentGacha {
			var oldGacha, newGacha map[string]json.RawMessage
			json.Unmarshal(object["gacha"], &oldGacha)
			body, _ := json.Marshal(current.Gacha)
			json.Unmarshal(body, &newGacha)
			if oldGacha == nil {
				oldGacha = map[string]json.RawMessage{}
			}
			mergeObjects(oldGacha, newGacha, 3)
			object["gacha"], _ = json.Marshal(oldGacha)
		}
	}
	if !p.ProgressOnly {
		var progress map[string]json.RawMessage
		json.Unmarshal(object["capturedProgress"], &progress)
		progress["worldHistory"], _ = json.Marshal(current.Progress.World)
		progress["moons"], _ = json.Marshal(current.Progress.Moons)
		object["capturedProgress"], _ = json.Marshal(progress)
		// Only historical scene snapshots are changed. Furniture, collection rewards,
		// daily limits and dungeon runs remain in their existing modules.
		var scene map[string]json.RawMessage
		json.Unmarshal(object["scene"], &scene)
		if scene == nil {
			scene = map[string]json.RawMessage{}
		}
		var sceneMap map[string]json.RawMessage
		json.Unmarshal(scene["sceneMap"], &sceneMap)
		if sceneMap == nil {
			sceneMap = map[string]json.RawMessage{}
		}
		for id, info := range current.GetSceneModel().GetSceneMap() {
			key := fmt.Sprint(id)
			var row map[string]json.RawMessage
			json.Unmarshal(sceneMap[key], &row)
			if row == nil {
				row = map[string]json.RawMessage{}
			}
			if info.Captured != nil {
				row["captured"], _ = json.Marshal(info.Captured)
			}
			var collections map[string]json.RawMessage
			json.Unmarshal(row["collections"], &collections)
			if collections == nil {
				collections = map[string]json.RawMessage{}
			}
			for kind, col := range info.Collections {
				if !col.PreserveMoonHistory {
					continue
				}
				k := fmt.Sprint(int32(kind))
				var saved map[string]json.RawMessage
				json.Unmarshal(collections[k], &saved)
				if saved == nil {
					saved = map[string]json.RawMessage{}
				}
				saved["collectedMoonIds"], _ = json.Marshal(col.CollectedMoonIds)
				saved["preserveMoonHistory"], _ = json.Marshal(true)
				collections[k], _ = json.Marshal(saved)
			}
			if len(collections) > 0 {
				row["collections"], _ = json.Marshal(collections)
			}
			sceneMap[key], _ = json.Marshal(row)
		}
		scene["sceneMap"], _ = json.Marshal(sceneMap)
		object["scene"], _ = json.Marshal(scene)
	}

	var updated []byte
	if p.ProgressOnly {
		updates := map[string]json.RawMessage{}
		if p.BlessingTreeOnly {
			if addedTreeNodes > 0 {
				updates["blessingTrees"], _ = json.Marshal(current.BlessingTrees)
			}
		} else if p.ShopHistoryOnly {
			updates["shop"] = object["shop"]
		} else {
			updates["gameplayProgress"] = object["gameplayProgress"]
		}
		if !preserveCurrentGacha && !p.BlessingTreeOnly && p.Player.GameplayProgress != nil && len(p.Player.GameplayProgress.GachaList) > 0 {
			updates["gacha"] = object["gacha"]
		}
		updated, e = patchJSONModules(raw, updates)
	} else {
		updated, e = json.Marshal(object)
	}
	if e != nil {
		return nil, e
	}
	compressed, e := compress(updated)
	if e != nil {
		return nil, e
	}
	if !bytes.Equal(raw, updated) {
		if _, e = tx.Exec("UPDATE of_game SET bin_data=?,updated_at=? WHERE user_id=?", compressed, time.Now().UTC().Format(time.RFC3339Nano), id); e != nil {
			return nil, e
		}
	}
	if e = checkOffline(database, instance); e != nil {
		return nil, e
	}
	result := map[string]any{"uid": p.UID, "target_user_id": id, "world_history_only": true, "progress_only": p.ProgressOnly, "backup": dbcopy, "counts": p.Counts, "source_sha256": digest}
	result["no_change"] = bytes.Equal(raw, updated)
	result["target_database"] = filepath.Clean(database)
	result["target_instance"] = filepath.Clean(instance)
	result["achievement_before"] = achievementBefore
	if p.Player.GameplayProgress == nil || len(p.Player.GameplayProgress.Groups) == 0 {
		result["achievement_source"] = map[string]any{"available": false, "groups": nil, "nonzero": nil, "reason": "source-does-not-carry-group-snapshots"}
	} else {
		result["achievement_source"] = importAchievementSummary(p.Player)
	}
	result["achievement_after"] = importAchievementSummary(&current)
	if p.ShopHistoryOnly {
		result["shop_history_only"] = true
		result["shop_purchase_grids"] = current.ObservedShopPurchaseGrids()
	}
	if p.BlessingTreeOnly {
		result["blessing_tree_only"] = true
		result["blessing_tree_nodes_added"] = addedTreeNodes
	}
	if m := p.Player.WorldHistory().WorldLevelManual; m != nil {
		result["manual_world_level_correction"] = m
	}
	if p.ManualAbyss != nil {
		result["manual_abyss_correction"] = p.ManualAbyss
	}
	return p.commitImport(tx, result, backup)
}

func importAchievementSummary(player *model.Player) map[string]any {
	plan := &Plan{Player: player, Counts: map[string]int{}}
	plan.gameplayCounts()
	return map[string]any{"available": plan.Counts["global_achievement_diagnostic_unavailable"] == 0, "groups": plan.Counts["global_achievement_groups"], "nonzero": plan.Counts["global_achievement_nonzero"]}
}
