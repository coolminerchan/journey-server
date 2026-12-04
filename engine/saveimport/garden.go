package saveimport

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/game/model"
	wire "gucooing/lolo/protocol/proto"
)

type GardenLayout struct {
	Owner     uint32                `json:"owner"`
	Name      string                `json:"name"`
	Furniture int                   `json:"furniture"`
	Source    string                `json:"source"`
	Layout    *wire.SceneGardenData `json:"-"`
}
type GardenArchive struct {
	Kind     string           `json:"kind"`
	SHA256   string           `json:"sha256"`
	Layouts  []*GardenLayout  `json:"layouts"`
	Targets  []map[string]any `json:"targets"`
	Warnings []string         `json:"warnings"`
	Filename string           `json:"-"`
}

var gardenMetadata = regexp.MustCompile(`^garden_(\d+)_.+items\.json$`)
var nestedGarden = regexp.MustCompile(`^gardens/garden_.+_(\d+)\.zip$`)

func ReadGardenArchive(filename, database string) (*GardenArchive, error) {
	f, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil || !stat.Mode().IsRegular() || stat.Size() > maxArchive {
		return nil, errors.New("家园包类型或大小无效")
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxArchive+1))
	if err != nil || len(raw) > maxArchive {
		return nil, errors.New("家园包超过读取上限")
	}
	sum := sha256.Sum256(raw)
	result := &GardenArchive{Kind: "garden", SHA256: hex.EncodeToString(sum[:]), Filename: filename, Layouts: []*GardenLayout{}, Targets: []map[string]any{}, Warnings: []string{"仅替换目标账号的家园布局，原家园访问设置、角色、装备和生活记录保留", "所需家具不足时仅补足已摆放数量，不重复发放；摆放角色需要重新布置"}}
	byOwner := map[uint32]*GardenLayout{}
	add := func(owner uint32, name, source string, layout *wire.SceneGardenData) error {
		if owner == 0 || layout == nil || len(layout.GardenFurnitureInfoMap) > 20000 || len(name) > 256 {
			return errors.New("家园归属或家具数量无效")
		}
		for id, item := range layout.GardenFurnitureInfoMap {
			if id <= 0 || item == nil || item.FurnitureId != id || item.FurnitureItemId == 0 || item.LayerNum > 10000 {
				return errors.New("家园家具编号或层级无效")
			}
		}
		if old := byOwner[owner]; old == nil || len(layout.GardenFurnitureInfoMap) > old.Furniture {
			byOwner[owner] = &GardenLayout{Owner: owner, Name: name, Source: source, Furniture: len(layout.GardenFurnitureInfoMap), Layout: pb.Clone(layout).(*wire.SceneGardenData)}
		} else if old.Name == "" && name != "" {
			old.Name = name
		}
		return nil
	}
	var total uint64
	entries := 0
	var scan func([]byte, string, uint32, int) error
	scan = func(data []byte, prefix string, declared uint32, depth int) error {
		archive, e := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if e != nil {
			return errors.New("请选择有效的家园 ZIP")
		}
		members := map[string]*zip.File{}
		for _, member := range archive.File {
			entries++
			n := member.Name
			if entries > 20000 || len(n) > 512 || strings.HasPrefix(n, "/") || strings.ContainsAny(n, "\\:\x00") || path.Clean(n) != strings.TrimSuffix(n, "/") || member.Mode()&os.ModeSymlink != 0 || member.Flags&1 != 0 {
				return errors.New("家园 ZIP 路径或文件条目无效")
			}
			for _, part := range strings.Split(n, "/") {
				if part == ".." {
					return errors.New("家园 ZIP 路径无效")
				}
			}
			if _, ok := members[n]; ok {
				return errors.New("家园 ZIP 含重复文件")
			}
			members[n] = member
			if member.UncompressedSize64 > maxArchive || total > maxArchive-member.UncompressedSize64 {
				return errors.New("家园 ZIP 解压总量超过上限")
			}
			total += member.UncompressedSize64
			if !member.FileInfo().IsDir() {
				in, e := member.Open()
				if e != nil {
					return e
				}
				count, e := io.Copy(io.Discard, io.LimitReader(in, int64(member.UncompressedSize64)+1))
				in.Close()
				if e != nil || uint64(count) != member.UncompressedSize64 {
					return errors.New("家园 ZIP 完整性检查失败")
				}
			}
		}
		names := make([]string, 0, len(members))
		for n := range members {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			member := members[n]
			relative := strings.TrimPrefix(n, "export/")
			if match := nestedGarden.FindStringSubmatch(relative); match != nil && depth == 0 {
				owner, e := strconv.ParseUint(match[1], 10, 32)
				if e != nil || owner == 0 {
					return errors.New("嵌套家园包归属无效")
				}
				body, e := boundedRead(member, maxArchive)
				if e != nil {
					return e
				}
				if e = scan(body, prefix+n+"/", uint32(owner), 1); e != nil {
					return e
				}
				continue
			}
			if match := gardenMetadata.FindStringSubmatch(path.Base(n)); match != nil {
				body, e := boundedRead(member, maxMessage)
				if e != nil {
					return e
				}
				var document struct {
					Meta struct {
						Owner  uint32 `json:"owner_uid"`
						Name   string `json:"owner_name"`
						Scene  uint32 `json:"scene_id"`
						Binary string `json:"bin_file"`
						Count  *int   `json:"furniture_count"`
					} `json:"_meta"`
				}
				if json.Unmarshal(body, &document) != nil {
					return errors.New("家园索引格式无效")
				}
				meta := document.Meta
				owner, e := strconv.ParseUint(match[1], 10, 32)
				if e != nil || owner == 0 || uint32(owner) != meta.Owner || meta.Scene != 9999 || declared != 0 && declared != meta.Owner || meta.Binary == "" || path.Base(meta.Binary) != meta.Binary || strings.ContainsAny(meta.Binary, "\\:\x00") {
					return errors.New("家园索引归属或布局路径无效")
				}
				binary := members[path.Join(path.Dir(n), meta.Binary)]
				if binary == nil {
					return errors.New("家园包缺少索引指向的布局")
				}
				body, e = boundedRead(binary, maxMessage)
				if e != nil {
					return e
				}
				layout := &wire.SceneGardenData{}
				if pb.Unmarshal(body, layout) != nil {
					return errors.New("家园布局无法解码")
				}
				if meta.Count != nil && *meta.Count != len(layout.GardenFurnitureInfoMap) {
					return errors.New("家园索引家具数量不一致")
				}
				if e = add(meta.Owner, meta.Name, prefix+n, layout); e != nil {
					return e
				}
			} else if strings.HasSuffix(n, "_SceneDataNotice.bin") {
				body, e := boundedRead(member, maxMessage)
				if e != nil {
					return e
				}
				notice := &wire.SceneDataNotice{}
				if pb.Unmarshal(body, notice) != nil {
					return errors.New("家园场景响应无法解码")
				}
				if notice.Status != 0 && notice.Status != 1 {
					continue
				}
				scene := notice.Data
				if scene == nil || scene.SceneId != 9999 || scene.SceneGardenData == nil {
					continue
				}
				owner := scene.ChannelId
				if owner == 0 {
					owner = scene.ChannelLabel
				}
				if declared != 0 && owner != declared {
					return errors.New("嵌套家园包与场景屋主不一致")
				}
				name := ""
				for _, p := range scene.Players {
					if p.PlayerId == owner {
						name = p.PlayerName
					}
				}
				if e = add(owner, name, prefix+n, scene.SceneGardenData); e != nil {
					return e
				}
			}
		}
		return nil
	}
	if err = scan(raw, "", 0, 0); err != nil {
		return nil, err
	}
	for _, layout := range byOwner {
		result.Layouts = append(result.Layouts, layout)
	}
	sort.Slice(result.Layouts, func(i, j int) bool { return result.Layouts[i].Owner < result.Layouts[j].Owner })
	if len(result.Layouts) == 0 {
		return nil, errors.New("未找到可导入的家园布局，请选择家园 ZIP 或装修合集")
	}
	if database != "" {
		db, e := openDB(database, "ro")
		if e != nil {
			return nil, e
		}
		defer db.Close()
		rows, e := db.Query("SELECT u.sdk_uid,b.nick_name FROM of_user u JOIN of_game g ON u.user_id=g.user_id LEFT JOIN of_game_basic b ON u.user_id=b.user_id WHERE length(g.bin_data)>0 ORDER BY u.sdk_uid")
		if e != nil {
			return nil, e
		}
		defer rows.Close()
		for rows.Next() {
			var uid uint32
			var name sql.NullString
			if e = rows.Scan(&uid, &name); e != nil {
				return nil, e
			}
			result.Targets = append(result.Targets, map[string]any{"uid": uid, "name": name.String})
		}
		if e = rows.Err(); e != nil {
			return nil, e
		}
	}
	return result, nil
}

func ApplyGarden(p *GardenArchive, database, instance, digest string, owner, uid uint32, replace bool) (any, error) {
	if p.SHA256 != digest || digest == "" {
		return nil, errors.New("家园包已变化，请重新预览")
	}
	if !replace {
		return nil, errors.New("请明确确认替换所选账号的家园布局")
	}
	if uid == 0 {
		return nil, errors.New("请选择本服目标账号 UID")
	}
	var source *GardenLayout
	for _, layout := range p.Layouts {
		if layout.Owner == owner {
			source = layout
		}
	}
	if source == nil {
		return nil, errors.New("请选择本次预览中的源家园")
	}
	if err := checkOffline(database, instance); err != nil {
		return nil, err
	}
	unlock, err := LockDatabase(database)
	if err != nil {
		return nil, err
	}
	defer unlock()
	db, err := openDB(database, "rw")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	var target uint32
	var matches int
	if err = db.QueryRow("SELECT count(*),COALESCE(min(user_id),0) FROM of_user WHERE sdk_uid=?", uid).Scan(&matches, &target); err != nil || matches != 1 {
		return nil, errors.New("目标 UID 不存在或映射不唯一，请先导入目标账号")
	}
	// Only configured furniture IDs may enter the owned inventory.
	configRaw, err := os.ReadFile(filepath.Join(instance, "config.json"))
	if err != nil {
		return nil, err
	}
	var config struct{ Resources struct{ ResourcePath string } }
	if json.Unmarshal(configRaw, &config) != nil || config.Resources.ResourcePath == "" {
		return nil, errors.New("实例缺少家具资源目录")
	}
	resource := config.Resources.ResourcePath
	if !filepath.IsAbs(resource) {
		resource = filepath.Join(instance, resource)
	}
	itemRaw, err := os.ReadFile(filepath.Join(resource, "Excel", "Item.json"))
	if err != nil {
		return nil, errors.New("无法核对本服家具资源")
	}
	var catalog struct {
		Item struct {
			Datas []struct {
				ID            uint32
				NewBagItemTag int32
			}
		}
	}
	if json.Unmarshal(itemRaw, &catalog) != nil {
		return nil, errors.New("本服物品资源无效")
	}
	allowed := map[uint32]bool{}
	for _, item := range catalog.Item.Datas {
		if item.NewBagItemTag == 34 {
			allowed[item.ID] = true
		}
	}
	counts := map[uint32]int64{}
	home := &model.SceneGardenData{SceneId: 9999, UserId: target}
	if err = copyFields(home, source.Layout); err != nil {
		return nil, err
	}
	for _, item := range home.GardenFurnitureInfoMap {
		if !allowed[item.FurnitureItemId] {
			return nil, fmt.Errorf("本服版本没有家具 %d，未执行导入", item.FurnitureItemId)
		}
		counts[item.FurnitureItemId]++
	}
	folder := filepath.Join(filepath.Dir(database), "garden-import-backups", time.Now().UTC().Format("20060102-150405.000000000"))
	if err = os.MkdirAll(folder, 0700); err != nil {
		return nil, err
	}
	backup := filepath.Join(folder, "before-import.db")
	if _, err = db.Exec("VACUUM INTO ?", backup); err != nil {
		return nil, err
	}
	checked, err := openDB(backup, "ro")
	if err != nil {
		return nil, err
	}
	var integrity string
	err = checked.QueryRow("PRAGMA quick_check").Scan(&integrity)
	checked.Close()
	if err != nil || integrity != "ok" {
		return nil, errors.New("家园导入前备份校验失败")
	}
	copyPath := filepath.Join(folder, "source-garden.zip")
	if err = copyExclusive(p.Filename, copyPath); err != nil {
		return nil, err
	}
	copied, err := os.ReadFile(copyPath)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(copied)
	if hex.EncodeToString(sum[:]) != p.SHA256 {
		return nil, errors.New("家园包在导入前发生变化，请重新预览")
	}
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var packed []byte
	if err = tx.QueryRow("SELECT bin_data FROM of_game WHERE user_id=?", target).Scan(&packed); err != nil {
		return nil, errors.New("目标账号尚无完整存档，请先导入账号")
	}
	raw, err := decompress(packed)
	if err != nil {
		return nil, err
	}
	var player model.Player
	if err = json.Unmarshal(raw, &player); err != nil {
		return nil, err
	}
	var document map[string]json.RawMessage
	if err = json.Unmarshal(raw, &document); err != nil {
		return nil, err
	}
	var items map[string]json.RawMessage
	if len(document["item"]) > 0 {
		err = json.Unmarshal(document["item"], &items)
	}
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = map[string]json.RawMessage{}
	}
	var baseRaw map[uint32]json.RawMessage
	if len(items["itemBaseInfo"]) > 0 {
		if err = json.Unmarshal(items["itemBaseInfo"], &baseRaw); err != nil {
			return nil, err
		}
	}
	if baseRaw == nil {
		baseRaw = map[uint32]json.RawMessage{}
	}
	itemModel := player.GetItemModel()
	baseItems := itemModel.GetItemBaseMap()
	placed := map[uint32]*model.FurnitureItemInfo{}
	granted := int64(0)
	for id, count := range counts {
		entry := baseItems[id]
		if entry != nil && (entry.Num < 0 || entry.ItemType != wire.EBagItemTag_EBagItemTag_Furniture) {
			return nil, errors.New("目标账号已有物品类型与家具冲突")
		}
		if entry == nil {
			entry = &model.ItemBaseInfo{ItemId: id, ItemType: wire.EBagItemTag_EBagItemTag_Furniture, PackType: wire.PackType_PackType_Inventory}
			baseItems[id] = entry
		}
		if entry.Num < count {
			granted += count - entry.Num
			entry.Num = count
			var fields map[string]json.RawMessage
			if len(baseRaw[id]) > 0 {
				if err = json.Unmarshal(baseRaw[id], &fields); err != nil {
					return nil, err
				}
			} else {
				encoded, _ := json.Marshal(entry)
				json.Unmarshal(encoded, &fields)
			}
			fields["num"], _ = json.Marshal(count)
			baseRaw[id], _ = json.Marshal(fields)
		}
		placed[id] = &model.FurnitureItemInfo{ItemId: id, Num: count}
	}
	items["itemBaseInfo"], _ = json.Marshal(baseRaw)
	items["furnitureItemMap"], _ = json.Marshal(placed)
	document["item"], _ = json.Marshal(items)
	var characters map[string]json.RawMessage
	if len(document["character"]) > 0 {
		if err = json.Unmarshal(document["character"], &characters); err != nil {
			return nil, err
		}
		if characters == nil {
			characters = map[string]json.RawMessage{}
		}
		characters["placedCharacters"] = json.RawMessage("[]")
		document["character"], _ = json.Marshal(characters)
	}
	updated, err := json.Marshal(document)
	if err != nil {
		return nil, err
	}
	compressed, err := compress(updated)
	if err != nil {
		return nil, err
	}
	if _, err = tx.Exec("UPDATE of_game SET bin_data=?,updated_at=? WHERE user_id=?", compressed, time.Now().UTC().Format(time.RFC3339Nano), target); err != nil {
		return nil, err
	}
	layoutJSON, err := json.Marshal(home.GardenFurnitureInfoMap)
	if err != nil {
		return nil, err
	}
	if _, err = tx.Exec("INSERT INTO of_home(user_id,scene_id,garden_name,likes_num,access_player_num,left_like_num,is_open,password,password_expire_time,garden_furniture_info_map,placed_character_map) VALUES(?,9999,'',0,0,0,0,'',0,?,'[]') ON CONFLICT(user_id,scene_id) DO UPDATE SET garden_furniture_info_map=excluded.garden_furniture_info_map,placed_character_map=excluded.placed_character_map", target, layoutJSON); err != nil {
		return nil, err
	}
	var saved []byte
	if err = tx.QueryRow("SELECT garden_furniture_info_map FROM of_home WHERE user_id=? AND scene_id=9999", target).Scan(&saved); err != nil || !bytes.Equal(saved, layoutJSON) {
		return nil, errors.New("家园写入后核对失败，已回滚")
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	receipt := map[string]any{"kind": "garden", "uid": uid, "target_user_id": target, "source_owner": owner, "furniture": source.Furniture, "furniture_added": granted, "backup": backup, "sha256": p.SHA256, "committed": true}
	receiptRaw, _ := json.MarshalIndent(receipt, "", "  ")
	if e := os.WriteFile(filepath.Join(folder, "receipt.json"), receiptRaw, 0600); e != nil {
		receipt["receipt_warning"] = "家园已导入，但记录文件未保存"
	}
	return receipt, nil
}
