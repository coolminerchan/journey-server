package saveimport

import (
	"encoding/json"
	"errors"
	"fmt"
	"gucooing/lolo/gdconf"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func (p *Plan) initBlessingTreeEvidence() {
	p.blessingEvidence = map[uint32][]uint32{}
	for id, nodes := range p.Player.BlessingTrees {
		p.blessingEvidence[id] = append([]uint32(nil), nodes...)
		p.Counts["blessing_tree_nodes"] += len(nodes)
	}
	p.Counts["blessing_tree_pages"] = len(p.blessingEvidence)
	p.SnapshotPolicy = "祈愿树专用：选择已有存档后验证本服配置，仅合并合法历史节点，不扣费、不发奖，其它模块保留"
}

// save-import runs without starting the engine or loading its global game
// configuration. Bind validation to the actual selected instance/database and
// read only its tree table, rather than relying on a test's global catalog.
func (p *Plan) validateBlessingTreeEvidence(database, instance string) error {
	if !p.BlessingTreeOnly {
		return nil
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
		return errors.New("祈愿树预览需要所选实例的 config.json 和实际资源表")
	}
	var cfg struct {
		Resources struct{ ResourcePath string }
		DB        struct {
			DSN string `json:"dsn"`
		}
	}
	if json.Unmarshal(raw, &cfg) != nil || cfg.Resources.ResourcePath == "" || cfg.DB.DSN == "" {
		return errors.New("祈愿树补充缺少本服资源或数据库配置")
	}
	configured := strings.Split(cfg.DB.DSN, "?")[0]
	if !filepath.IsAbs(configured) {
		configured = filepath.Join(instance, configured)
	}
	a, _ := filepath.Abs(configured)
	b, _ := filepath.Abs(database)
	if !strings.EqualFold(a, b) {
		return errors.New("祈愿树补充的数据库与所选实例不一致")
	}
	resource := cfg.Resources.ResourcePath
	if !filepath.IsAbs(resource) {
		resource = filepath.Join(instance, resource)
	}
	body, e := os.ReadFile(filepath.Join(resource, "Excel", "BlessingTree.json"))
	if e != nil {
		return errors.New("无法核对本服祈愿树配置")
	}
	var table struct {
		BlessingTree     struct{ Datas []gdconf.BlessDefinition }
		BlessingTreeInfo struct{ Datas []gdconf.BlessPage }
	}
	if json.Unmarshal(body, &table) != nil || len(table.BlessingTree.Datas) == 0 || len(table.BlessingTreeInfo.Datas) == 0 {
		return errors.New("本服祈愿树配置无效")
	}
	c := &gdconf.ActivityCatalog{BlessTrees: map[uint32]gdconf.BlessDefinition{}, BlessPages: map[uint32]gdconf.BlessPage{}}
	for _, r := range table.BlessingTree.Datas {
		c.BlessTrees[r.ID] = r
	}
	for _, r := range table.BlessingTreeInfo.Datas {
		c.BlessPages[r.ID] = r
	}
	return p.prepareBlessingTreeEvidence(c)
}

// Only confirmed configured nodes are eligible for an additive supplement.
// Raw evidence is retained in its archive; unknown definitions are reported,
// never converted to completed nodes, currency costs or reward grants.
func (p *Plan) prepareBlessingTreeEvidence(c *gdconf.ActivityCatalog) error {
	if c == nil {
		return errors.New("祈愿树配置尚未加载，不能验证历史节点")
	}
	valid := map[uint32][]uint32{}
	p.Counts["blessing_tree_nodes"], p.Counts["blessing_tree_pages"], p.Counts["blessing_tree_unknown_nodes"] = 0, 0, 0
	var ids []int
	for id := range p.blessingEvidence {
		ids = append(ids, int(id))
	}
	sort.Ints(ids)
	for _, number := range ids {
		id := uint32(number)
		definition, ok := c.BlessTrees[id]
		page, exists := c.BlessPages[definition.BlessingTreeInfoID]
		allowed := map[uint32]bool{}
		if ok && exists {
			for _, row := range page.BlessingTreeInfoGroupInfo {
				allowed[row.BoxID] = true
			}
		}
		for _, node := range p.blessingEvidence[id] {
			if node == 0 || !allowed[node] {
				p.Counts["blessing_tree_unknown_nodes"]++
				continue
			}
			valid[id] = append(valid[id], node)
			p.Counts["blessing_tree_nodes"]++
		}
	}
	p.Player.BlessingTrees = valid
	p.Counts["blessing_tree_pages"] = len(valid)
	p.SnapshotPolicy = "祈愿树专用：同 UID 历史节点只增不减，其它存档模块原样保留；不会扣费或自动发奖"
	p.Warnings = append(p.Warnings, "祈愿树专用补充：只合并原始成功响应中可验证的节点，不扣月亮、不发节点奖励，不覆盖本服已解锁节点或其它模块")
	if n := p.Counts["blessing_tree_unknown_nodes"]; n > 0 {
		p.Warnings = append(p.Warnings, fmt.Sprintf("%d 个祈愿树节点未匹配当前配置，仅保留原始证据，不自动应用", n))
	}
	return nil
}
