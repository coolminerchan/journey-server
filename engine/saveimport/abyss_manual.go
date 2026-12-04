package saveimport

import (
	"encoding/json"
	"errors"
	"gucooing/lolo/protocol/excel"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (p *Plan) validateManualAbyss(database, instance string) error {
	if p.ManualAbyss == nil {
		return nil
	}
	if !p.ProgressOnly {
		return errors.New("人工深渊修正只能使用同 UID 的进度补充入口")
	}
	if instance == "" {
		// The GUI preview passes its selected database. Normal layouts place
		// config.json alongside it or one directory above (game/db/lolo.db).
		dir := filepath.Dir(database)
		for _, candidate := range []string{dir, filepath.Dir(dir)} {
			if _, e := os.Stat(filepath.Join(candidate, "config.json")); e == nil {
				instance = candidate
				break
			}
		}
	}
	raw, e := os.ReadFile(filepath.Join(instance, "config.json"))
	if e != nil || instance == "" {
		return errors.New("人工深渊预览需要所选实例的 config.json 和实际资源表")
	}
	var cfg struct {
		Resources struct{ ResourcePath string }
		DB        struct {
			DSN string `json:"dsn"`
		}
	}
	if json.Unmarshal(raw, &cfg) != nil || cfg.Resources.ResourcePath == "" || cfg.DB.DSN == "" {
		return errors.New("人工深渊修正缺少本服资源或数据库配置")
	}
	configured := strings.Split(cfg.DB.DSN, "?")[0]
	if !filepath.IsAbs(configured) {
		configured = filepath.Join(instance, configured)
	}
	a, _ := filepath.Abs(configured)
	b, _ := filepath.Abs(database)
	if !strings.EqualFold(a, b) {
		return errors.New("人工深渊修正的数据库与所选实例不一致")
	}
	resource := cfg.Resources.ResourcePath
	if !filepath.IsAbs(resource) {
		resource = filepath.Join(instance, resource)
	}
	read := func(name string, out any) error {
		body, err := os.ReadFile(filepath.Join(resource, "Excel", name))
		if err != nil {
			return err
		}
		return json.Unmarshal(body, out)
	}
	var all excel.AllAbyssDatas
	var dungeons excel.AllDungeonDatas
	if read("Abyss.json", &all) != nil || read("Dungeon.json", &dungeons) != nil {
		return errors.New("无法核对本服深渊赛季及普通关卡配置")
	}
	byID := map[uint32]*excel.DungeonConfigure{}
	for _, r := range dungeons.GetDungeon().GetDatas() {
		byID[uint32(r.ID)] = r
	}
	return p.ManualAbyss.Validate(p.UID, &all, func(id uint32) *excel.DungeonConfigure { return byID[id] }, time.Now())
}
