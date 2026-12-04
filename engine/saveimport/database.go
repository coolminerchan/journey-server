package saveimport

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "github.com/glebarez/go-sqlite"
	"gucooing/lolo/game/model"
)

type PreviewReport struct {
	*Plan
	TargetUserID    uint32 `json:"target_user_id"`
	ExistingSave    bool   `json:"existing_save"`
	Database        string `json:"database"`
	RequiresReplace bool   `json:"requires_replace"`
}

func databaseURI(filename, mode string) string {
	p := filepath.ToSlash(filename)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	u := url.URL{Scheme: "file", Path: p}
	return u.String() + "?mode=" + mode + "&_pragma=busy_timeout(2000)"
}
func openDB(filename, mode string) (*sql.DB, error) {
	absolute, err := filepath.Abs(filename)
	if err != nil {
		return nil, err
	}
	st, err := os.Lstat(absolute)
	if err != nil || !st.Mode().IsRegular() {
		return nil, errors.New("请选择已初始化的游戏数据库")
	}
	db, err := sql.Open("sqlite", databaseURI(absolute, mode))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}
func Preview(p *Plan, database string) (*PreviewReport, error) {
	if e := p.validateBlessingTreeEvidence(database, ""); e != nil {
		return nil, e
	}
	if e := p.validateManualAbyss(database, ""); e != nil {
		return nil, e
	}
	db, err := openDB(database, "ro")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	report := &PreviewReport{Plan: p, Database: database}
	var id uint32
	var matches int
	err = db.QueryRow("SELECT count(*),COALESCE(min(user_id),0) FROM of_user WHERE sdk_uid=?", p.UID).Scan(&matches, &id)
	if matches > 1 {
		return nil, errors.New("数据库中同一登录 UID 对应多个角色，不能自动导入")
	}
	if err != nil && err != sql.ErrNoRows {
		return nil, errors.New("数据库结构不兼容")
	}
	report.TargetUserID = id
	if id != 0 {
		var count int
		if err = db.QueryRow("SELECT count(*) FROM of_game WHERE user_id=? AND length(bin_data)>0", id).Scan(&count); err != nil {
			return nil, err
		}
		report.ExistingSave = count > 0
		report.RequiresReplace = count > 0
		if count > 0 {
			var packed []byte
			if err = db.QueryRow("SELECT bin_data FROM of_game WHERE user_id=?", id).Scan(&packed); err != nil {
				return nil, err
			}
			old, err := decompress(packed)
			if err != nil {
				return nil, err
			}
			merged, err := mergePlayer(old, p)
			if err != nil {
				return nil, err
			}
			var native model.Player
			if err = json.Unmarshal(merged, &native); err != nil {
				return nil, err
			}
			p.Blockers = missingReferences(&native)
		}
	}
	return report, nil
}

func decompress(data []byte) ([]byte, error) {
	r, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("旧存档压缩格式无效")
	}
	defer r.Close()
	raw, err := io.ReadAll(io.LimitReader(r, 64<<20+1))
	if err != nil || len(raw) > 64<<20 {
		return nil, errors.New("旧存档超出上限或已损坏")
	}
	var p model.Player
	if json.Unmarshal(raw, &p) != nil {
		return nil, errors.New("旧存档类型与当前核心不兼容")
	}
	if err := p.Header.Validate(); err != nil {
		return nil, err
	}
	return raw, nil
}
func compress(data []byte) ([]byte, error) {
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	if _, err := w.Write(data); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// Merge maps of instances, replacing complete observed records but preserving
// other instances/modules. Never merge individual fields from different snapshots.
func mergeObjects(old, new map[string]json.RawMessage, depth int) {
	for k, v := range new {
		if depth > 0 && len(v) > 0 && v[0] == '{' {
			var a, b map[string]json.RawMessage
			if json.Unmarshal(old[k], &a) == nil && a != nil && json.Unmarshal(v, &b) == nil {
				mergeObjects(a, b, depth-1)
				v, _ = json.Marshal(a)
			}
		}
		old[k] = v
	}
}
func mergePlayer(old []byte, p *Plan) ([]byte, error) {
	var oldNative model.Player
	if len(old) > 0 {
		if err := json.Unmarshal(old, &oldNative); err != nil {
			return nil, err
		}
	}
	delta, err := json.Marshal(p.Player)
	if err != nil {
		return nil, err
	}
	var base, add map[string]json.RawMessage
	if len(old) > 0 {
		if json.Unmarshal(old, &base) != nil {
			return nil, errors.New("旧存档 JSON 无效")
		}
	}
	if base == nil {
		base = map[string]json.RawMessage{}
	}
	if err = json.Unmarshal(delta, &add); err != nil {
		return nil, err
	}
	for name, v := range add {
		if name == "item" || name == "character" || name == "dungeon" || name == "scene" || name == "capturedProgress" || name == "garden" {
			var a, b map[string]json.RawMessage
			json.Unmarshal(base[name], &a)
			json.Unmarshal(v, &b)
			if a == nil {
				a = map[string]json.RawMessage{}
			}
			depth := 1
			if name == "capturedProgress" {
				depth = 0
				if !p.SceneProcessesObserved {
					delete(b, "sceneProcesses")
				}
				for _, snapshots := range []string{"moons", "life", "lifeHistory", "contacts", "socialLists"} {
					if incoming, ok := b[snapshots]; ok {
						var previous, observed map[string]json.RawMessage
						json.Unmarshal(a[snapshots], &previous)
						json.Unmarshal(incoming, &observed)
						if previous == nil {
							previous = map[string]json.RawMessage{}
						}
						mergeObjects(previous, observed, 0)
						b[snapshots], _ = json.Marshal(previous)
					}
				}
			}
			if name == "scene" {
				b["worldLevel"], _ = json.Marshal(p.Player.Scene.WorldLevel)
				b["cur_pet_instance_id"], _ = json.Marshal(p.Player.Scene.CurPetInstanceId)
			}
			if name == "garden" {
				depth = 2
			}
			if name == "scene" {
				depth = 3
			}
			if name == "dungeon" {
				var oldScenes, newScenes map[string]json.RawMessage
				json.Unmarshal(a["sceneDungeons"], &oldScenes)
				json.Unmarshal(b["sceneDungeons"], &newScenes)
				if oldScenes == nil {
					oldScenes = map[string]json.RawMessage{}
				}
				mergeObjects(oldScenes, newScenes, 1)
				b["sceneDungeons"], _ = json.Marshal(oldScenes)
			}
			mergeObjects(a, b, depth)
			v, _ = json.Marshal(a)
		}
		base[name] = v
	}
	// Replacing an account restores observed basic progress, and must not resume
	// a previous local run/cast against the newly restored wallet.
	delete(base, "gameplayLevel")
	delete(base, "dungeonRun")
	delete(base, "lifeStudies")
	if raw := base["fishing"]; len(raw) > 0 {
		var history map[string]json.RawMessage
		if json.Unmarshal(raw, &history) == nil {
			delete(history, "pending")
			base["fishing"], _ = json.Marshal(history)
		}
	}
	result, err := json.Marshal(base)
	if err != nil {
		return nil, err
	}
	var typed model.Player
	if err = json.Unmarshal(result, &typed); err != nil {
		return nil, err
	}
	// Older imports and live local progress must not be erased by an empty or
	// partial replacement capture. Merge only monotonic history, never rewards.
	if oldNative.Progress != nil {
		typed.MergeWorldHistory(&oldNative)
	}
	typed.MergeGameplayProgress(&oldNative)
	// Keep allocator above every retained or imported instance without wrapping.
	max := typed.Item.InstanceIndex
	if oldNative.Item != nil && oldNative.Item.InstanceIndex > max {
		max = oldNative.Item.InstanceIndex
	}
	for id := range typed.Item.ItemWeaponMap {
		if id > max {
			max = id
		}
	}
	for id := range typed.Item.ItemArmorMap {
		if id > max {
			max = id
		}
	}
	for id := range typed.Item.ItemPosterMap {
		if id > max {
			max = id
		}
	}
	for id := range typed.Item.ItemPetInfoMap {
		if id > max {
			max = id
		}
	}
	if max >= ^uint32(0)-1 {
		return nil, errors.New("物品编号分配器溢出")
	}
	var items map[string]json.RawMessage
	json.Unmarshal(base["item"], &items)
	items["instanceIndex"], _ = json.Marshal(max)
	base["item"], _ = json.Marshal(items)
	if typed.Progress != nil && typed.Progress.World != nil {
		var progress map[string]json.RawMessage
		json.Unmarshal(base["capturedProgress"], &progress)
		if progress == nil {
			progress = map[string]json.RawMessage{}
		}
		progress["worldHistory"], _ = json.Marshal(typed.Progress.World)
		progress["moons"], _ = json.Marshal(typed.Progress.Moons)
		base["capturedProgress"], _ = json.Marshal(progress)
		var scene map[string]json.RawMessage
		json.Unmarshal(base["scene"], &scene)
		if scene == nil {
			scene = map[string]json.RawMessage{}
		}
		var maps map[string]json.RawMessage
		json.Unmarshal(scene["sceneMap"], &maps)
		if maps == nil {
			maps = map[string]json.RawMessage{}
		}
		for id, info := range typed.Scene.SceneMap {
			if info.Captured != nil {
				key := fmt.Sprint(id)
				var row map[string]json.RawMessage
				json.Unmarshal(maps[key], &row)
				if row == nil {
					row = map[string]json.RawMessage{}
				}
				row["captured"], _ = json.Marshal(info.Captured)
				maps[key], _ = json.Marshal(row)
			}
		}
		scene["sceneMap"], _ = json.Marshal(maps)
		base["scene"], _ = json.Marshal(scene)
	}
	return json.Marshal(base)
}

func checkOffline(database, instance string) error {
	if instance == "" {
		return errors.New("导入需要明确选择服务实例")
	}
	raw, err := os.ReadFile(filepath.Join(instance, "config.json"))
	if err != nil {
		return errors.New("无法读取所选服务实例配置")
	}
	var config struct {
		DB struct {
			Type string `json:"dbType"`
			DSN  string `json:"dsn"`
		}
		GateWay struct {
			OuterAddr string `json:"OuterAddr"`
			OuterIP   string `json:"OuterIp"`
			OuterPort int    `json:"OuterPort"`
		}
		HttpNet struct {
			InnerIP   string `json:"InnerIp"`
			InnerPort string `json:"InnerPort"`
		}
	}
	if json.Unmarshal(raw, &config) != nil || config.DB.Type != "sqlite" {
		return errors.New("当前恢复仅支持 SQLite 服务实例")
	}
	configured := strings.Split(config.DB.DSN, "?")[0]
	if !filepath.IsAbs(configured) {
		configured = filepath.Join(instance, configured)
	}
	a, _ := filepath.Abs(configured)
	b, _ := filepath.Abs(database)
	if !strings.EqualFold(a, b) {
		return errors.New("所选数据库与服务实例配置不一致")
	}
	gameEndpoint := config.GateWay.OuterAddr
	if gameEndpoint == "" {
		gameEndpoint = net.JoinHostPort(config.GateWay.OuterIP, fmt.Sprint(config.GateWay.OuterPort))
	}
	for _, endpoint := range []string{gameEndpoint, net.JoinHostPort(config.HttpNet.InnerIP, config.HttpNet.InnerPort)} {
		host, port, err := net.SplitHostPort(endpoint)
		if err != nil || port == "" || port == "0" {
			return errors.New("服务实例监听配置无效")
		}
		if host == "0.0.0.0" || host == "::" {
			host = "127.0.0.1"
		}
		c, err := net.DialTimeout("tcp", net.JoinHostPort(host, port), 250*time.Millisecond)
		if err == nil {
			c.Close()
			return errors.New("请先正常退出游戏并停止所选服务，再导入账号")
		}
	}
	return nil
}

func Apply(p *Plan, database, instance, digest string, replace bool) (any, error) {
	if p.ProgressOnly {
		return nil, errors.New("进度补充档请使用进度补充入口，不能完整导入账号")
	}
	if p.WorldLevelOnly {
		return nil, errors.New("世界等级补充档请使用历史补充入口，不能完整导入账号")
	}
	if digest == "" || digest != p.SHA256 {
		return nil, errors.New("备份已变化，请重新预览")
	}
	if e := p.validateDailyTaskArchive(database, instance); e != nil {
		return nil, e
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
	report, err := Preview(p, database)
	if err != nil {
		return nil, err
	}
	if report.ExistingSave && !replace {
		return nil, errors.New("该 UID 已有存档，请在预览中明确选择更新已有账号")
	}
	if len(p.Blockers) > 0 {
		return nil, errors.New("备份和现有存档缺少被引用的装备，请先补齐后重新预览")
	}
	db, err := openDB(database, "rw")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	folder := filepath.Join(filepath.Dir(database), "import-backups", time.Now().UTC().Format("20060102-150405.000000000"))
	if err = os.MkdirAll(folder, 0700); err != nil {
		return nil, err
	}
	backup := filepath.Join(folder, "before-import.db")
	if _, err = db.Exec("VACUUM INTO ?", backup); err != nil {
		return nil, err
	}
	backupDB, err := openDB(backup, "ro")
	if err != nil {
		return nil, err
	}
	var integrity string
	err = backupDB.QueryRow("PRAGMA quick_check").Scan(&integrity)
	backupDB.Close()
	if err != nil || integrity != "ok" {
		return nil, errors.New("原存档快照校验失败，未执行导入")
	}
	if err = copyExclusive(p.SourcePath, filepath.Join(folder, "source-account.zip")); err != nil {
		return nil, err
	}
	copied, err := os.ReadFile(filepath.Join(folder, "source-account.zip"))
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(copied)
	if hex.EncodeToString(sum[:]) != p.SHA256 {
		return nil, errors.New("原账号备份在恢复过程中发生变化，请重新预览")
	}
	sources, _ := json.MarshalIndent(p.Sources, "", "  ")
	if err = os.WriteFile(filepath.Join(folder, "sources.json"), sources, 0600); err != nil {
		return nil, err
	}
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var id uint32
	err = tx.QueryRow("SELECT user_id FROM of_user WHERE sdk_uid=?", p.UID).Scan(&id)
	if err == sql.ErrNoRows {
		var last uint64
		if err = tx.QueryRow("SELECT COALESCE(MAX(user_id),999999) FROM of_user").Scan(&last); err != nil {
			return nil, err
		}
		if last < 999999 {
			last = 999999
		}
		if last >= uint64(^uint32(0)) {
			return nil, errors.New("用户编号空间已满")
		}
		id = uint32(last + 1)
		if _, err = tx.Exec("INSERT INTO of_user(user_id,sdk_uid,ban) VALUES(?,?,0)", id, p.UID); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	var previous []byte
	err = tx.QueryRow("SELECT bin_data FROM of_game WHERE user_id=?", id).Scan(&previous)
	if err != nil && err != sql.ErrNoRows {
		return nil, err
	}
	var original []byte
	if len(previous) > 0 {
		original, err = decompress(previous)
		if err != nil {
			return nil, err
		}
	}
	merged, err := mergePlayer(original, p)
	if err != nil {
		return nil, err
	}
	var mergedPlayer model.Player
	if err = json.Unmarshal(merged, &mergedPlayer); err != nil {
		return nil, err
	}
	if len(missingReferences(&mergedPlayer)) > 0 {
		return nil, errors.New("导入后的队伍或装备引用不完整")
	}
	p.Basic.CharacterId = mergedPlayer.Team.TeamInfo.Char1
	compressed, err := compress(merged)
	if err != nil {
		return nil, err
	}
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err = tx.Exec("INSERT INTO of_game(user_id,created_at,updated_at,bin_data) VALUES(?,?,?,?) ON CONFLICT(user_id) DO UPDATE SET updated_at=excluded.updated_at,bin_data=excluded.bin_data", id, stamp, stamp, compressed); err != nil {
		return nil, err
	}
	if err = saveBasic(tx, id, stamp, p); err != nil {
		return nil, err
	}
	for sceneID, home := range p.Homes {
		home.UserId = id
		if preferences := p.HomePreferences; preferences != nil {
			home.IsOpen = preferences.IsOpen
			home.Password = preferences.Password
			home.PasswordExpireTime = preferences.PasswordExpireTime
		}
		furniture, _ := json.Marshal(home.GardenFurnitureInfoMap)
		characters, _ := json.Marshal(home.PlacedCharacterMap)
		statement := "INSERT INTO of_home(user_id,scene_id,garden_name,likes_num,access_player_num,left_like_num,is_open,password,password_expire_time,garden_furniture_info_map,placed_character_map) VALUES(?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(user_id,scene_id) DO UPDATE SET garden_name=excluded.garden_name,likes_num=excluded.likes_num,access_player_num=excluded.access_player_num,left_like_num=excluded.left_like_num,garden_furniture_info_map=excluded.garden_furniture_info_map,placed_character_map=excluded.placed_character_map"
		if p.HomePreferences != nil {
			statement += ",is_open=excluded.is_open,password=excluded.password,password_expire_time=excluded.password_expire_time"
		}
		_, err = tx.Exec(statement, id, sceneID, home.GardenName, home.LikesNum, home.AccessPlayerNum, home.LeftLikeNum, home.IsOpen, home.Password, home.PasswordExpireTime, furniture, characters)
		if err != nil {
			return nil, err
		}
	}
	// Read through the real native model before committing the transaction.
	var check []byte
	if err = tx.QueryRow("SELECT bin_data FROM of_game WHERE user_id=?", id).Scan(&check); err != nil {
		return nil, err
	}
	plain, err := decompress(check)
	if err != nil {
		return nil, err
	}
	var native model.Player
	if err = json.Unmarshal(plain, &native); err != nil {
		return nil, err
	}
	if err = verifyNative(p, &native); err != nil {
		return nil, err
	}
	for key, expected := range p.Player.Item.ItemWeaponMap {
		got := native.Item.ItemWeaponMap[key]
		if got == nil || got.WeaponId != expected.WeaponId {
			return nil, errors.New("武器实例读回不一致")
		}
	}
	if err = checkOffline(database, instance); err != nil {
		return nil, err
	}
	receipt := map[string]any{"schema_version": 1, "uid": p.UID, "source_player_id": p.PlayerID, "target_user_id": id, "source_sha256": p.SHA256, "counts": p.Counts, "warnings": p.Warnings, "backup": backup, "snapshot_policy": p.SnapshotPolicy, "saved_at": stamp}
	return p.commitImport(tx, receipt, folder)
}
func copyExclusive(source, target string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err = io.Copy(out, in); err != nil {
		return err
	}
	return out.Sync()
}
func saveBasic(tx *sql.Tx, id uint32, stamp string, p *Plan) error {
	b := p.Basic
	_, err := tx.Exec("INSERT INTO of_game_basic(user_id,nick_name,level,exp,head,sex,phone_background,sign,birthday,is_hide_birthday,avatar_frame,pendant,account_type,character_id,hide_value,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(user_id) DO UPDATE SET nick_name=excluded.nick_name,level=excluded.level,exp=excluded.exp,head=excluded.head,sex=excluded.sex,phone_background=excluded.phone_background,sign=excluded.sign,birthday=excluded.birthday,is_hide_birthday=excluded.is_hide_birthday,avatar_frame=excluded.avatar_frame,pendant=excluded.pendant,account_type=excluded.account_type,character_id=excluded.character_id,hide_value=excluded.hide_value,updated_at=excluded.updated_at", id, b.NickName, b.Level, b.Exp, b.Head, b.Sex, b.PhoneBackground, b.Sign, b.Birthday, b.IsHideBirthday, b.AvatarFrame, b.Pendant, b.AccountType, b.CharacterId, b.HideValue, stamp, stamp)
	return err
}
