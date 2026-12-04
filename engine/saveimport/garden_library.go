package saveimport

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gucooing/lolo/game/model"
)

func gardenLibraryPath(instance string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(instance, "config.json"))
	if err != nil {
		return "", err
	}
	var cfg struct{ Resources struct{ DataPath string } }
	if json.Unmarshal(raw, &cfg) != nil || cfg.Resources.DataPath == "" {
		return "", errors.New("实例缺少家园收藏目录")
	}
	path := cfg.Resources.DataPath
	if !filepath.IsAbs(path) {
		path = filepath.Join(instance, path)
	}
	return filepath.Join(path, "ArchivedGardens.json"), nil
}

func GardenLibraryList(instance string) (any, error) {
	path, err := gardenLibraryPath(instance)
	if err != nil {
		return nil, err
	}
	lib, err := model.ReadArchivedGardens(path)
	if err != nil {
		return nil, err
	}
	rows := []map[string]any{}
	for _, row := range lib.Gardens {
		rows = append(rows, map[string]any{"owner": row.Owner, "name": row.Name, "furniture": len(row.Garden.GardenFurnitureInfoMap)})
	}
	return map[string]any{"gardens": rows}, nil
}

// StoreGarden keeps observed homes as separate visitor destinations. It never
// creates an account, changes the player's inventory or overwrites their home.
func StoreGarden(p *GardenArchive, database, instance, digest string, owner uint32) (any, error) {
	if digest == "" || digest != p.SHA256 {
		return nil, errors.New("家园包已变化，请重新预览")
	}
	if err := checkOffline(database, instance); err != nil {
		return nil, err
	}
	unlock, err := LockDatabase(database)
	if err != nil {
		return nil, err
	}
	defer unlock()
	path, err := gardenLibraryPath(instance)
	if err != nil {
		return nil, err
	}
	base, _ := filepath.Abs(instance)
	absolute, _ := filepath.Abs(path)
	rel, err := filepath.Rel(base, absolute)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, errors.New("家园收藏必须保存到当前存档目录")
	}
	lib, err := model.ReadArchivedGardens(path)
	if err != nil {
		return nil, err
	}
	db, err := openDB(database, "rw")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	var cfg struct{ Resources struct{ ResourcePath string } }
	raw, err := os.ReadFile(filepath.Join(instance, "config.json"))
	if err != nil || json.Unmarshal(raw, &cfg) != nil {
		return nil, errors.New("实例配置无效")
	}
	resource := cfg.Resources.ResourcePath
	if !filepath.IsAbs(resource) {
		resource = filepath.Join(instance, resource)
	}
	raw, err = os.ReadFile(filepath.Join(resource, "Excel", "Item.json"))
	if err != nil {
		return nil, err
	}
	var catalog struct {
		Item struct {
			Datas []struct {
				ID            uint32
				NewBagItemTag int32
			}
		}
	}
	if json.Unmarshal(raw, &catalog) != nil {
		return nil, errors.New("家具资源无效")
	}
	allowed := map[uint32]bool{}
	for _, row := range catalog.Item.Datas {
		if row.NewBagItemTag == 34 {
			allowed[row.ID] = true
		}
	}
	updated := 0
	for _, source := range p.Layouts {
		if owner != 0 && source.Owner != owner {
			continue
		}
		var collision int
		if err = db.QueryRow("SELECT count(*) FROM of_user WHERE sdk_uid=? OR user_id=?", source.Owner, source.Owner).Scan(&collision); err != nil {
			return nil, err
		}
		if collision != 0 {
			return nil, fmt.Errorf("家园编号 %d 与本地账号冲突，请选择其他屋主", source.Owner)
		}
		channel := model.ArchivedGardenChannelStart
		var old *model.ArchivedGarden
		for _, row := range lib.Gardens {
			if row.Owner == source.Owner {
				old = row
			}
			if row.ChannelID >= channel {
				channel = row.ChannelID + 1
			}
		}
		if old != nil {
			channel = old.ChannelID
		}
		if channel < model.ArchivedGardenChannelStart || channel > model.ArchivedGardenChannelEnd || len(lib.Gardens) >= 1000 && old == nil {
			return nil, errors.New("家园收藏已达上限")
		}
		if err = db.QueryRow("SELECT count(*) FROM of_user WHERE user_id=?", channel).Scan(&collision); err != nil || collision != 0 {
			return nil, errors.New("家园收藏房间编号冲突")
		}
		garden := &model.SceneGardenData{SceneId: 9999, UserId: channel}
		if err = copyFields(garden, source.Layout); err != nil {
			return nil, err
		}
		for _, item := range garden.GardenFurnitureInfoMap {
			if !allowed[item.FurnitureItemId] {
				return nil, fmt.Errorf("本服没有家具 %d，未保存", item.FurnitureItemId)
			}
		}
		if garden.GardenName == "" {
			garden.GardenName = source.Name
		}
		garden.IsOpen, garden.Password, garden.PasswordExpireTime = true, "", 0
		row := &model.ArchivedGarden{Owner: source.Owner, Name: source.Name, ChannelID: channel, SHA256: digest, Garden: garden}
		if old == nil {
			lib.Gardens = append(lib.Gardens, row)
		} else {
			*old = *row
		}
		updated++
	}
	if updated == 0 {
		return nil, errors.New("请选择预览中的家园")
	}
	encoded, err := json.Marshal(lib)
	if err != nil || len(encoded) > 64<<20 {
		return nil, errors.New("家园收藏超过保存上限")
	}
	folder := filepath.Join(filepath.Dir(database), "garden-library-backups", time.Now().UTC().Format("20060102-150405.000000000"))
	if err = os.MkdirAll(folder, 0700); err != nil {
		return nil, err
	}
	backup := filepath.Join(folder, "before-import.db")
	if _, err = db.Exec("VACUUM INTO ?", backup); err != nil {
		return nil, err
	}
	if old, e := os.ReadFile(path); e == nil {
		if err = os.WriteFile(filepath.Join(folder, "ArchivedGardens.json"), old, 0600); err != nil {
			return nil, err
		}
	} else if !os.IsNotExist(e) {
		return nil, e
	}
	copyPath := filepath.Join(folder, "source-garden.zip")
	if err = copyExclusive(p.Filename, copyPath); err != nil {
		return nil, err
	}
	copyRaw, err := os.ReadFile(copyPath)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(copyRaw)
	if hex.EncodeToString(sum[:]) != digest {
		return nil, errors.New("家园包已变化，请重新预览")
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	staged, err := os.CreateTemp(filepath.Dir(path), ".garden-library-*.json")
	if err != nil {
		return nil, err
	}
	defer os.Remove(staged.Name())
	if _, err = staged.Write(encoded); err != nil {
		staged.Close()
		return nil, err
	}
	if err = staged.Sync(); err != nil {
		staged.Close()
		return nil, err
	}
	staged.Close()
	if _, err = model.ReadArchivedGardens(staged.Name()); err != nil {
		return nil, err
	}
	if err = os.Rename(staged.Name(), path); err != nil {
		return nil, err
	}
	return map[string]any{"kind": "garden_library", "stored": updated, "total": len(lib.Gardens), "backup": backup}, nil
}
