package saveimport

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	pb "google.golang.org/protobuf/proto"
	wire "gucooing/lolo/protocol/proto"
)

// The offline CLI does not initialize global game configuration. Validate only
// the exact selected instance's Quest table, after preserving the source PB.
func (p *Plan) validateDailyTaskArchive(database, instance string) error {
	if p.Player.GameplayProgress == nil || len(p.Player.GameplayProgress.DailyTaskArchive) == 0 {
		return nil
	}
	var task wire.PlayerDailyTask
	if pb.Unmarshal(p.Player.GameplayProgress.DailyTaskArchive, &task) != nil {
		return errors.New("原四槽任务快照无法读取")
	}
	if instance == "" {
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
		return errors.New("四槽任务预览需要所选实例的config.json与实际Quest表")
	}
	var cfg struct {
		Resources struct{ ResourcePath string }
		DB        struct {
			DSN string `json:"dsn"`
		}
	}
	if json.Unmarshal(raw, &cfg) != nil || cfg.Resources.ResourcePath == "" || cfg.DB.DSN == "" {
		return errors.New("四槽任务验证缺少实例资源或数据库配置")
	}
	configured := strings.Split(cfg.DB.DSN, "?")[0]
	if !filepath.IsAbs(configured) {
		configured = filepath.Join(instance, configured)
	}
	a, _ := filepath.Abs(configured)
	b, _ := filepath.Abs(database)
	if !strings.EqualFold(a, b) {
		return errors.New("四槽任务的数据库与所选实例不一致")
	}
	resource := cfg.Resources.ResourcePath
	if !filepath.IsAbs(resource) {
		resource = filepath.Join(instance, resource)
	}
	body, e := os.ReadFile(filepath.Join(resource, "Excel", "Quest.json"))
	if e != nil || len(body) > 16<<20 {
		return errors.New("无法核对本服四槽任务配置")
	}
	var table struct {
		Quest struct {
			Datas []struct{ ID, NewType uint32 }
		}
	}
	if json.Unmarshal(body, &table) != nil || len(table.Quest.Datas) == 0 {
		return errors.New("本服Quest表无效")
	}
	types := map[uint32]uint32{}
	for _, row := range table.Quest.Datas {
		if _, duplicate := types[row.ID]; duplicate {
			return errors.New("本服Quest表有重复定义")
		}
		types[row.ID] = row.NewType
	}
	for slot, id := range task.Tasks {
		if slot == 0 || slot > 64 || types[id] != 7 {
			return errors.New("原四槽任务不属于本服合法随机任务目录，未补充")
		}
	}
	return nil
}
