package saveimport

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"gucooing/lolo/game/model"
)

// Supplement only the observed social modules. This does not replay inventory,
// life rewards, character progress, basic profile or home furniture.
func ApplySocial(p *Plan, database, instance, digest string) (any, error) {
	if p.SHA256 != digest || digest == "" {
		return nil, errors.New("备份已变化，请重新预览")
	}
	if len(p.Player.Progress.SocialLists) == 0 {
		return nil, errors.New("这份备份缺少可验证的好友列表分类，请使用保留请求上下文的账号包")
	}
	if err := checkOffline(database, instance); err != nil {
		return nil, err
	}
	release, err := LockDatabase(database)
	if err != nil {
		return nil, err
	}
	defer release()
	if receipt, lookupErr := p.existingReceipt(database); lookupErr != nil || receipt != nil {
		return receipt, lookupErr
	}
	storage, err := openDB(database, "rw")
	if err != nil {
		return nil, err
	}
	defer storage.Close()
	var id uint32
	if err = storage.QueryRow("SELECT user_id FROM of_user WHERE sdk_uid=?", p.UID).Scan(&id); err != nil {
		return nil, errors.New("请先导入这个 UID 的账号存档")
	}
	folder := filepath.Join(filepath.Dir(database), "social-backups", time.Now().UTC().Format("20060102-150405.000000000"))
	if err = os.MkdirAll(folder, 0700); err != nil {
		return nil, err
	}
	backup := filepath.Join(folder, "before-social.db")
	if _, err = storage.Exec("VACUUM INTO ?", backup); err != nil {
		return nil, err
	}
	if err = copyExclusive(p.SourcePath, filepath.Join(folder, "source-account.zip")); err != nil {
		return nil, err
	}
	copied, err := ReadArchive(filepath.Join(folder, "source-account.zip"))
	if err != nil {
		return nil, err
	}
	if copied.Digest != digest {
		return nil, errors.New("好友来源在补充过程中发生变化")
	}
	tx, err := storage.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var packed []byte
	if err = tx.QueryRow("SELECT bin_data FROM of_game WHERE user_id=?", id).Scan(&packed); err != nil {
		return nil, err
	}
	raw, err := decompress(packed)
	if err != nil {
		return nil, err
	}
	var player model.Player
	if json.Unmarshal(raw, &player) != nil || player.Progress == nil || player.Progress.SourceUID != p.UID {
		return nil, errors.New("好友来源与当前存档 UID 不一致")
	}
	var base map[string]json.RawMessage
	json.Unmarshal(raw, &base)
	var progress map[string]json.RawMessage
	json.Unmarshal(base["capturedProgress"], &progress)
	var lists map[string]json.RawMessage
	json.Unmarshal(progress["socialLists"], &lists)
	if lists == nil {
		lists = map[string]json.RawMessage{}
	}
	incoming, _ := json.Marshal(p.Player.Progress.SocialLists)
	var add map[string]json.RawMessage
	json.Unmarshal(incoming, &add)
	mergeObjects(lists, add, 0)
	progress["socialLists"], _ = json.Marshal(lists)
	base["capturedProgress"], _ = json.Marshal(progress)
	updated, _ := json.Marshal(base)
	compressed, err := compress(updated)
	if err != nil {
		return nil, err
	}
	if _, err = tx.Exec("UPDATE of_game SET bin_data=?,updated_at=? WHERE user_id=?", compressed, time.Now().UTC().Format(time.RFC3339Nano), id); err != nil {
		return nil, err
	}
	if err = checkOffline(database, instance); err != nil {
		return nil, err
	}
	result := map[string]any{"uid": p.UID, "target_user_id": id, "social_lists": len(add), "friends": p.Counts["social_type_2"], "backup": backup, "social_only": true, "source_sha256": digest}
	return p.commitImport(tx, result, folder)
}
