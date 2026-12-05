package saveimport

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/upgradematerials"
	"gucooing/lolo/protocol/proto"
	"io"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type offlineResource struct {
	ID     uint32
	Amount int64
	Name   string
}

var offlineResources = map[string]offlineResource{
	"coins":               {101, 1000000, "金币"},
	"starstones":          {102, 10000, "星石"},
	"diamonds":            {108, 10000, "菱石"},
	"capsule-tokens":      {126, 100, "扭蛋币"},
	"anniversary-coins":   {134, 100, "周年币"},
	"anniversary-tickets": {6044, 10, "抽奖券"},
	"doll-tickets":        {114, 10, "玩偶服兑换券"},
	"meow-coins":          {109, 10000, "喵币"},
	"rota-points":         {119, 10000, "ROTA点数（积分商店用）"},
}

const offlineResourceLimit int64 = 2000000000

type offlineContext struct {
	DataPath        string
	Wardrobe        *gdconf.WardrobeCatalog
	Furniture       *gdconf.FurnitureGrantCatalog
	FurnitureLayout []byte
	Resource        string
	Fingerprint     []byte
	Policy          *gdconf.EmoteAssetQualification
	CurrencyTypes   map[uint32]int32
}

type OfflineOptionReport struct {
	UpgradeTotal int `json:"upgrade_total,omitempty"`
	UpgradeAdded int `json:"upgrade_added,omitempty"`
	*model.FurnitureGrantSummary
	Wardrobe     *model.WardrobeGrantPlan `json:"wardrobe,omitempty"`
	UID          uint32                   `json:"uid"`
	TargetUserID uint32                   `json:"target_user_id"`
	Operation    string                   `json:"operation"`
	SHA256       string                   `json:"sha256"`
	ItemID       uint32                   `json:"item_id,omitempty"`
	Resource     string                   `json:"resource,omitempty"`
	Amount       int64                    `json:"amount,omitempty"`
	Before       int64                    `json:"before,omitempty"`
	After        int64                    `json:"after,omitempty"`
	ChatAdded    int                      `json:"chat_added,omitempty"`
	ActionsAdded int                      `json:"actions_added,omitempty"`
	ChatTotal    int                      `json:"chat_total,omitempty"`
	ActionsTotal int                      `json:"actions_total,omitempty"`
	NoChange     bool                     `json:"no_change"`
	Committed    bool                     `json:"committed"`
	Backup       string                   `json:"backup,omitempty"`
}

func readOfflineFile(path string, limit int64) ([]byte, error) {
	st, e := os.Lstat(path)
	if e != nil || !st.Mode().IsRegular() || st.Size() > limit {
		return nil, errors.New("单机选项文件缺失、过大或路径不是普通文件")
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, limit+1))
	if e != nil {
		return nil, e
	}
	if int64(len(b)) > limit {
		return nil, errors.New("单机选项文件过大")
	}
	return b, nil
}

func noOfflineLinks(path string) error {
	path, e := filepath.Abs(path)
	if e != nil {
		return e
	}
	for {
		info, e := os.Lstat(path)
		if e != nil || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("单机存档路径不能经过符号链接或目录联接")
		}
		parent := filepath.Dir(path)
		if parent == path {
			return nil
		}
		path = parent
	}
}

func offlineOptionContext(database, instance string, uid uint32) (*offlineContext, error) {
	if uid == 0 || database == "" || instance == "" {
		return nil, errors.New("请选择本机单机存档")
	}
	absolute, e := filepath.Abs(instance)
	if e != nil {
		return nil, e
	}
	folder := filepath.Dir(absolute)
	if filepath.Base(absolute) != "game" || filepath.Base(folder) != strconv.FormatUint(uint64(uid), 10) {
		return nil, errors.New("单机选项仅支持所选 UID 的本机存档目录")
	}
	if e = noOfflineLinks(absolute); e != nil {
		return nil, e
	}
	if e = noOfflineLinks(database); e != nil {
		return nil, e
	}
	actual, e := filepath.EvalSymlinks(database)
	if e != nil {
		return nil, e
	}
	expected, e := filepath.EvalSymlinks(filepath.Join(absolute, "db", "lolo.db"))
	if e != nil {
		return nil, e
	}
	if !strings.EqualFold(actual, expected) {
		return nil, errors.New("单机数据库与所选存档不一致")
	}
	metadata, e := readOfflineFile(filepath.Join(folder, "save.json"), 1<<20)
	if e != nil {
		return nil, e
	}
	var saved struct {
		UID json.RawMessage `json:"uid"`
	}
	if json.Unmarshal(metadata, &saved) != nil {
		return nil, errors.New("单机存档记录无效")
	}
	stored, e := strconv.ParseUint(strings.Trim(string(saved.UID), "\""), 10, 32)
	if e != nil || uint32(stored) != uid {
		return nil, errors.New("单机存档 UID 不一致")
	}
	raw, e := readOfflineFile(filepath.Join(absolute, "config.json"), 1<<20)
	if e != nil {
		return nil, e
	}
	var config struct {
		OfflineSave struct {
			Version uint32 `json:"version"`
			UID     uint32 `json:"uid"`
		}
		Resources struct{ ResourcePath, DataPath string }
		GateWay   struct {
			OuterIp, OuterAddr string
			OuterPort          int
		}
		HttpNet   struct{ InnerIp, InnerPort string }
		LogServer struct{ OuterIp string }
	}
	if json.Unmarshal(raw, &config) != nil || config.OfflineSave.Version != 1 || config.OfflineSave.UID != uid {
		return nil, errors.New("请从单机界面重新预览选项")
	}
	for _, host := range []string{config.GateWay.OuterIp, config.HttpNet.InnerIp, config.LogServer.OuterIp} {
		ip := net.ParseIP(host)
		if ip == nil || !ip.IsLoopback() {
			return nil, errors.New("单机选项只允许本机回环世界")
		}
	}
	host, _, e := net.SplitHostPort(config.GateWay.OuterAddr)
	if e != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() {
		return nil, errors.New("单机网关不是本机回环地址")
	}
	resource := config.Resources.ResourcePath
	if !filepath.IsAbs(resource) {
		resource = filepath.Join(absolute, resource)
	}
	itemRaw, e := readOfflineFile(filepath.Join(resource, "Excel", "Item.json"), 16<<20)
	if e != nil {
		return nil, e
	}
	var items struct {
		Item struct {
			Datas []struct {
				ID            uint32
				NewBagItemTag int32
			}
		}
	}
	if json.Unmarshal(itemRaw, &items) != nil {
		return nil, errors.New("单机物品表无效")
	}
	types := map[uint32]int32{}
	for _, row := range items.Item.Datas {
		if _, ok := upgradematerials.Lookup(row.ID); ok {
			types[row.ID] = row.NewBagItemTag
			continue
		}
		for _, preset := range offlineResources {
			if row.ID == preset.ID {
				if _, ok := types[row.ID]; ok {
					return nil, errors.New("单机补给物品重复")
				}
				types[row.ID] = row.NewBagItemTag
			}
		}
	}
	for _, preset := range offlineResources {
		tag := int32(proto.EBagItemTag_EBagItemTag_Currency)
		if preset.ID == 6044 {
			tag = 12
		}
		if types[preset.ID] != tag {
			return nil, errors.New("单机补给物品类型不匹配")
		}
	}
	policyRaw, e := readOfflineFile(filepath.Join(resource, "Config", "EmoteAssetQualification.json"), 65536)
	if e != nil {
		return nil, e
	}
	decoder := json.NewDecoder(bytes.NewReader(policyRaw))
	decoder.DisallowUnknownFields()
	var policy gdconf.EmoteAssetQualification
	if e = decoder.Decode(&policy); e != nil {
		return nil, e
	}
	var extra any
	manifest, e := hex.DecodeString(policy.ManifestSHA256)
	if decoder.Decode(&extra) != io.EOF || e != nil || len(manifest) != 32 || policy.Version != 1 || policy.Source != "client-asset-evidence/local-defaults" || len(policy.TableSHA256) != 4 || len(policy.ChatDefaultIDs) == 0 || len(policy.ChatDefaultIDs) > 1000 || len(policy.ActionDefaultIDs) == 0 || len(policy.ActionDefaultIDs) > 1000 {
		return nil, errors.New("单机表情资源资格表无效")
	}
	fingerprint := sha256.New()
	fingerprint.Write(raw)
	fingerprint.Write(metadata)
	fingerprint.Write(itemRaw)
	fingerprint.Write(policyRaw)
	tables := map[string][]byte{}
	for _, name := range []string{"Chat.json", "Action.json", "Expression.json", "UI.json"} {
		body, e := readOfflineFile(filepath.Join(resource, "Excel", name), 16<<20)
		if e != nil {
			return nil, e
		}
		sum := sha256.Sum256(body)
		if hex.EncodeToString(sum[:]) != policy.TableSHA256[name] {
			return nil, errors.New("单机表情资源表已变化，请更新完整客户端")
		}
		tables[name] = body
		fingerprint.Write(body)
	}
	var chats struct {
		ChatEmotion struct {
			Datas []struct {
				ID                 uint32
				IsShow             bool
				AchieveConditionID uint32
			}
		}
	}
	var actions struct {
		ActionInfo struct {
			Datas []struct {
				ID         uint32
				AnimPrefab string
			}
		}
	}
	var expressions struct {
		Expression struct {
			Datas []struct {
				ExpressionGroupInfo []struct {
					ActionID           uint32
					IsShow             bool
					AchieveConditionID uint32
				}
			}
		}
	}
	if json.Unmarshal(tables["Chat.json"], &chats) != nil || json.Unmarshal(tables["Action.json"], &actions) != nil || json.Unmarshal(tables["Expression.json"], &expressions) != nil {
		return nil, errors.New("单机表情目录无效")
	}
	validChat, validAction, animation := map[uint32]bool{}, map[uint32]bool{}, map[uint32]bool{}
	for _, r := range chats.ChatEmotion.Datas {
		if r.IsShow || r.AchieveConditionID > 0 {
			validChat[r.ID] = true
		}
	}
	for _, r := range actions.ActionInfo.Datas {
		animation[r.ID] = r.AnimPrefab != ""
	}
	for _, r := range expressions.Expression.Datas {
		for _, g := range r.ExpressionGroupInfo {
			if (g.IsShow || g.AchieveConditionID > 0) && animation[g.ActionID] {
				validAction[g.ActionID] = true
			}
		}
	}
	for _, pair := range []struct {
		ids   []uint32
		valid map[uint32]bool
	}{{policy.ChatDefaultIDs, validChat}, {policy.ActionDefaultIDs, validAction}} {
		seen := map[uint32]bool{}
		for _, id := range pair.ids {
			if id == 0 || seen[id] || !pair.valid[id] {
				return nil, errors.New("单机解锁目录包含无效条目")
			}
			seen[id] = true
		}
	}
	allowed := map[uint32]bool{}
	for _, id := range policy.ActionDefaultIDs {
		allowed[id] = true
	}
	seen := map[uint32]bool{}
	for _, id := range policy.ActionExternalUnknownIDs {
		if !allowed[id] || seen[id] {
			return nil, errors.New("单机动作目录无效")
		}
		seen[id] = true
	}
	dataPath := config.Resources.DataPath
	if dataPath == "" {
		dataPath = "data"
	}
	if !filepath.IsAbs(dataPath) {
		dataPath = filepath.Join(absolute, dataPath)
	}
	return &offlineContext{DataPath: dataPath, Resource: resource, Fingerprint: fingerprint.Sum(nil), Policy: &policy, CurrencyTypes: types}, nil
}

func optionObject(raw []byte) ([]byte, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return []byte("{}"), nil
	}
	var object map[string]json.RawMessage
	if json.Unmarshal(raw, &object) != nil || object == nil {
		return nil, errors.New("单机存档模块格式无效")
	}
	return raw, nil
}

func planOfflineOption(raw, packed []byte, ctx *offlineContext, uid, id uint32, operation string) (*OfflineOptionReport, []byte, error) {
	var player model.Player
	if e := json.Unmarshal(raw, &player); e != nil {
		return nil, nil, e
	}
	var top map[string]json.RawMessage
	if json.Unmarshal(raw, &top) != nil || top == nil {
		return nil, nil, errors.New("单机存档内容无效")
	}
	report := &OfflineOptionReport{UID: uid, TargetUserID: id, Operation: operation}
	hash := sha256.New()
	hash.Write(ctx.Fingerprint)
	hash.Write(packed)
	fmt.Fprintf(hash, "/%d/%d/%s", uid, id, operation)
	report.SHA256 = hex.EncodeToString(hash.Sum(nil))
	updates := map[string]json.RawMessage{}
	if preset, ok := offlineResources[operation]; ok {
		current := player.GetItemModel().GetItemBaseInfo(preset.ID)
		if current != nil && (current.ItemId != preset.ID || current.ItemType != proto.EBagItemTag(ctx.CurrencyTypes[preset.ID]) || current.PackType != proto.PackType_PackType_Inventory || current.Num < 0) {
			return nil, nil, errors.New("所选资源的存档记录异常")
		}
		report.ItemID, report.Resource, report.Amount = preset.ID, preset.Name, preset.Amount
		if current != nil {
			report.Before = current.Num
		}
		if report.Before > offlineResourceLimit-preset.Amount {
			return nil, nil, errors.New("这项资源已达到单机补给上限")
		}
		report.After = report.Before + preset.Amount
		item, e := optionObject(top["item"])
		if e != nil {
			return nil, nil, e
		}
		var itemFields map[string]json.RawMessage
		json.Unmarshal(item, &itemFields)
		base, e := optionObject(itemFields["itemBaseInfo"])
		if e != nil {
			return nil, nil, e
		}
		var rows map[string]json.RawMessage
		json.Unmarshal(base, &rows)
		key := fmt.Sprint(preset.ID)
		row, e := optionObject(rows[key])
		if e != nil {
			return nil, nil, e
		}
		fields := map[string]json.RawMessage{}
		if current == nil {
			body, _ := json.Marshal(&model.ItemBaseInfo{ItemId: preset.ID, ItemType: proto.EBagItemTag(ctx.CurrencyTypes[preset.ID]), PackType: proto.PackType_PackType_Inventory})
			json.Unmarshal(body, &fields)
		}
		fields["num"], _ = json.Marshal(report.After)
		row, e = patchJSONModules(row, fields)
		if e != nil {
			return nil, nil, e
		}
		base, e = patchJSONModules(base, map[string]json.RawMessage{key: row})
		if e != nil {
			return nil, nil, e
		}
		updates["item"], e = patchJSONModules(item, map[string]json.RawMessage{"itemBaseInfo": base})
		if e != nil {
			return nil, nil, e
		}
	} else if operation == "upgrade-materials" {
		return planUpgradeMaterials(raw, top, &player, ctx, report)
	} else if operation == "wardrobe-unlocks" {
		return planOfflineWardrobe(raw, top, &player, ctx, report)
	} else if operation == "furniture-unlocks" {
		return planOfflineFurniture(raw, top, &player, ctx, report)
	} else if operation == "emotes" {
		report.ChatTotal, report.ActionsTotal = len(ctx.Policy.ChatDefaultIDs), len(ctx.Policy.ActionDefaultIDs)
		chat, e := optionObject(top["chat"])
		if e != nil {
			return nil, nil, e
		}
		var chatFields map[string]json.RawMessage
		json.Unmarshal(chat, &chatFields)
		rows, e := optionObject(chatFields["unLockExpression"])
		if e != nil {
			return nil, nil, e
		}
		var original map[string]json.RawMessage
		json.Unmarshal(rows, &original)
		added := map[string]json.RawMessage{}
		for _, chatID := range ctx.Policy.ChatDefaultIDs {
			key := fmt.Sprint(chatID)
			var item *model.ItemBaseInfo
			if b := original[key]; len(b) > 0 {
				if e = json.Unmarshal(b, &item); e != nil {
					return nil, nil, e
				}
			}
			if item != nil {
				if item.ItemId != chatID {
					return nil, nil, errors.New("已有表情记录身份不一致")
				}
				continue
			}
			added[key], _ = json.Marshal(&model.ItemBaseInfo{ItemId: chatID, Num: 1, ItemType: proto.EBagItemTag_EBagItemTag_Expression, PackType: proto.PackType_PackType_Inventory})
		}
		report.ChatAdded = len(added)
		if len(added) > 0 {
			rows, e = patchJSONModules(rows, added)
			if e != nil {
				return nil, nil, e
			}
			updates["chat"], e = patchJSONModules(chat, map[string]json.RawMessage{"unLockExpression": rows})
			if e != nil {
				return nil, nil, e
			}
		}
		existing := map[uint32]bool{}
		if player.OfflineExtras != nil {
			for _, action := range player.OfflineExtras.Actions {
				existing[action] = true
			}
		}
		owned := map[uint32]bool{}
		if player.Progress != nil && player.Progress.Actions != nil {
			for _, action := range player.Progress.Actions.ActionIdLst {
				owned[action] = true
			}
			for action := range player.Progress.Actions.StudyAction {
				owned[action] = true
			}
		}
		for _, action := range ctx.Policy.ActionDefaultIDs {
			if !existing[action] && !owned[action] {
				existing[action] = true
				report.ActionsAdded++
			}
		}
		if report.ActionsAdded > 0 {
			ids := make([]uint32, 0, len(existing))
			for action := range existing {
				ids = append(ids, action)
			}
			sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
			extra, e := optionObject(top["offlineExtras"])
			if e != nil {
				return nil, nil, e
			}
			actions, _ := json.Marshal(ids)
			updates["offlineExtras"], e = patchJSONModules(extra, map[string]json.RawMessage{"actions": actions})
			if e != nil {
				return nil, nil, e
			}
		}
	} else {
		return nil, nil, errors.New("请选择有效的单机选项")
	}
	updated, e := patchJSONModules(raw, updates)
	if e != nil {
		return nil, nil, e
	}
	report.NoChange = bytes.Equal(raw, updated)
	return report, updated, nil
}

func readOfflinePlayer(db *sql.DB, uid uint32) (uint32, []byte, error) {
	var count int
	var id uint32
	if e := db.QueryRow("SELECT count(*),COALESCE(min(user_id),0) FROM of_user WHERE sdk_uid=?", uid).Scan(&count, &id); e != nil {
		return 0, nil, e
	}
	if count != 1 || id == 0 {
		return 0, nil, errors.New("所选单机 UID 没有唯一角色")
	}
	var packed []byte
	if e := db.QueryRow("SELECT bin_data FROM of_game WHERE user_id=?", id).Scan(&packed); e != nil {
		return 0, nil, e
	}
	return id, packed, nil
}

// OfflineOptions is intentionally absent from the game protocol and server GUI.
// The launcher supplies a locally generated marker and a bound per-UID save.
func OfflineOptions(database, instance string, uid uint32, operation, digest string, apply bool) (*OfflineOptionReport, error) {
	if _, ok := offlineResources[operation]; !ok && operation != "upgrade-materials" && operation != "emotes" && operation != "furniture-unlocks" && operation != "wardrobe-unlocks" {
		return nil, errors.New("请选择有效的单机选项")
	}
	ctx, e := offlineOptionContext(database, instance, uid)
	if e != nil {
		return nil, e
	}
	if e = checkOffline(database, instance); e != nil {
		return nil, e
	}
	release, e := LockDatabase(database)
	if e != nil {
		return nil, e
	}
	defer release()
	mode := "ro"
	if apply {
		mode = "rw"
	}
	storage, e := openDB(database, mode)
	if e != nil {
		return nil, e
	}
	defer storage.Close()
	id, packed, e := readOfflinePlayer(storage, uid)
	if e != nil {
		return nil, e
	}
	raw, e := decompress(packed)
	if e != nil {
		return nil, e
	}
	if operation == "furniture-unlocks" {
		if e = bindOfflineFurniture(storage, ctx, id); e != nil {
			return nil, e
		}
	}
	if operation == "wardrobe-unlocks" {
		if e = bindOfflineWardrobe(ctx); e != nil {
			return nil, e
		}
	}
	report, updated, e := planOfflineOption(raw, packed, ctx, uid, id, operation)
	if e != nil {
		return nil, e
	}
	if !apply {
		return report, nil
	}
	if digest == "" || digest != report.SHA256 {
		return nil, errors.New("单机存档或选项已变化，请重新预览")
	}
	if report.NoChange {
		report.Committed = true
		return report, nil
	}
	folder, e := os.MkdirTemp(filepath.Join(filepath.Dir(database)), "offline-options-backup-")
	if e != nil {
		return nil, e
	}
	backup := filepath.Join(folder, "before-options.db")
	if _, e = storage.Exec("VACUUM INTO ?", backup); e != nil {
		return nil, e
	}
	verify, e := openDB(backup, "ro")
	if e != nil {
		return nil, e
	}
	var integrity string
	e = verify.QueryRow("PRAGMA quick_check").Scan(&integrity)
	verify.Close()
	if e != nil || integrity != "ok" {
		return nil, errors.New("单机备份核对失败，尚未应用选项")
	}
	encoded, e := compress(updated)
	if e != nil {
		return nil, e
	}
	tx, e := storage.Begin()
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	result, e := tx.Exec("UPDATE of_game SET bin_data=?,updated_at=? WHERE user_id=? AND bin_data=?", encoded, time.Now().UTC().Format(time.RFC3339Nano), id, packed)
	if e != nil {
		return nil, e
	}
	affected, e := result.RowsAffected()
	if e != nil || affected != 1 {
		return nil, errors.New("单机存档已变化，请重新预览")
	}
	if e = checkOffline(database, instance); e != nil {
		return nil, e
	}
	latest, e := offlineOptionContext(database, instance, uid)
	if e != nil {
		return nil, e
	}
	if operation == "furniture-unlocks" {
		if e = bindOfflineFurniture(tx, latest, id); e != nil {
			return nil, e
		}
	}
	if operation == "wardrobe-unlocks" {
		if e = bindOfflineWardrobe(latest); e != nil {
			return nil, e
		}
	}
	if !bytes.Equal(latest.Fingerprint, ctx.Fingerprint) {
		return nil, errors.New("单机配置或资源已变化，请重新预览")
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	report.Committed, report.Backup = true, backup
	receipt, _ := json.MarshalIndent(report, "", "  ")
	os.WriteFile(filepath.Join(folder, "receipt.json"), receipt, 0600)
	return report, nil
}
