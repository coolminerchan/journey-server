package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"gucooing/lolo/gdconf"
)

func init() {
	loloCmd.AddCommand(&cobra.Command{Use: "activity-manage", Short: "活动与通行证档期管理", DisableFlagParsing: true, SilenceUsage: true, RunE: func(_ *cobra.Command, args []string) error { return manageActivities(args) }})
}

type activityChoice struct {
	ID              uint32 `json:"id"`
	Template        uint32 `json:"template"`
	Kind            int32  `json:"kind"`
	Name            string `json:"name"`
	Opening         string `json:"opening"`
	Closing         string `json:"closing"`
	Scene           bool   `json:"scene"`
	Supported       bool   `json:"supported"`
	ResourceProblem string `json:"resource_problem,omitempty"`
}

func readPolicyFile(path string) ([]byte, string, error) {
	raw, e := os.ReadFile(path)
	if os.IsNotExist(e) {
		raw = []byte(`{"version":1,"premium_free":true}`)
		e = nil
	}
	if e != nil {
		return nil, "", e
	}
	if len(raw) > 128<<10 {
		return nil, "", errors.New("活动配置文件过大")
	}
	hash := sha256.Sum256(raw)
	return raw, hex.EncodeToString(hash[:]), nil
}
func decodeActivityPolicy(raw []byte, c *gdconf.ActivityCatalog) (*gdconf.ActivityPolicy, error) {
	return decodeActivityPolicyInput(raw, c, false)
}

func decodeActivityPolicyInput(raw []byte, c *gdconf.ActivityCatalog, stored bool) (*gdconf.ActivityPolicy, error) {
	p := c.DefaultPolicy()
	if stored {
		p.ShopCalendarVersion = 0
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if e := d.Decode(p); e != nil {
		return nil, e
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return nil, errors.New("配置包含额外内容")
	}
	if stored {
		c.MigrateOperatingShopPolicy(p)
	}
	if !stored {
		c.BindSelectedHistory(p)
	}
	return p, c.ValidatePolicy(p)
}
func manageActivities(args []string) error {
	if len(args) == 0 {
		return errors.New("请选择 catalog 或 apply")
	}
	verb := args[0]
	flags := flag.NewFlagSet("activity-manage", flag.ContinueOnError)
	cfgPath := flags.String("config", "config.json", "服务配置")
	policyInput := flags.String("policy-file", "", "待应用配置")
	expected := flags.String("expected-sha", "", "预览时的配置摘要")
	if e := flags.Parse(args[1:]); e != nil {
		return e
	}
	if flags.NArg() != 0 {
		return errors.New("多余参数")
	}
	if verb != "catalog" && verb != "apply" {
		return errors.New("不支持的活动管理操作")
	}
	path, e := filepath.Abs(*cfgPath)
	if e != nil {
		return e
	}
	raw, e := os.ReadFile(path)
	if e != nil {
		return e
	}
	var cfg struct {
		Resources struct{ ResourcePath, DataPath string }
	}
	if e = json.Unmarshal(bytes.TrimPrefix(raw, []byte{239, 187, 191}), &cfg); e != nil {
		return e
	}
	if cfg.Resources.ResourcePath == "" || cfg.Resources.DataPath == "" {
		return errors.New("服务配置缺少资源或数据目录")
	}
	absolute := func(p string) string {
		if filepath.IsAbs(p) {
			return p
		}
		return filepath.Join(filepath.Dir(path), p)
	}
	c, e := gdconf.LoadActivityCatalog(absolute(cfg.Resources.ResourcePath))
	if e != nil {
		return e
	}
	c.InstanceRules, e = gdconf.ReadGameplayRules(absolute(cfg.Resources.DataPath))
	if e != nil {
		return e
	}
	policyPath := filepath.Join(absolute(cfg.Resources.DataPath), "ActivityPolicy.json")
	current, digest, e := readPolicyFile(policyPath)
	if e != nil {
		return e
	}
	policy, e := decodeActivityPolicyInput(current, c, true)
	if e != nil {
		stored := c.DefaultPolicy()
		stored.ShopCalendarVersion = 0
		storedErr := json.Unmarshal(current, stored)
		if storedErr == nil {
			c.MigrateOperatingShopPolicy(stored)
		}
		if storedErr == nil && c.ValidateStoredPolicy(stored) == nil {
			policy = stored
			e = nil
		}
	}
	warning := ""
	if e != nil {
		policy = c.DefaultPolicy()
		warning = "原档期配置无效或包含未开放活动，请重新选择并保存。"
	}
	if problems := c.ResourceWarnings(policy); len(problems) > 0 {
		warning = strings.Join(problems, "\n")
	}
	backup := ""
	if verb == "apply" {
		if len(*expected) != 64 || !strings.EqualFold(digest, *expected) {
			return errors.New("档期配置已变化，请刷新后重试")
		}
		raw, e = os.ReadFile(*policyInput)
		if e != nil {
			return e
		}
		if len(raw) > 128<<10 {
			return errors.New("活动配置文件过大")
		}
		policy, e = decodeActivityPolicy(raw, c)
		if e != nil {
			return e
		}
		warning = ""
		for _, r := range c.Active(policy) {
			if !c.SupportedByPolicy(r, policy) {
				return fmt.Errorf("该档期暂未提供完整本地流程：%d", r.ID)
			}
		}
		policy.ChangedAt = time.Now().Unix()
		policy.ShopCalendarVersion = 1
		raw, e = json.MarshalIndent(policy, "", "  ")
		if e != nil {
			return e
		}
		raw = append(raw, '\n')
		if e = os.MkdirAll(filepath.Dir(policyPath), 0700); e != nil {
			return e
		}
		// Exclusive lock prevents two administrators from overwriting each other's preview.
		lock, e := os.OpenFile(policyPath+".lock", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return errors.New("已有档期修改正在保存，请稍后重试")
		}
		lock.Close()
		defer os.Remove(policyPath + ".lock")
		_, again, e := readPolicyFile(policyPath)
		if e != nil {
			return e
		}
		if again != digest {
			return errors.New("档期配置已变化，请刷新后重试")
		}
		if _, e = os.Stat(policyPath); e == nil {
			backup = policyPath + ".backup-" + time.Now().Format("20060102-150405.000000000")
			if e = os.WriteFile(backup, current, 0600); e != nil {
				return e
			}
		}
		tmp, e := os.CreateTemp(filepath.Dir(policyPath), ".activity-*.tmp")
		if e != nil {
			return e
		}
		name := tmp.Name()
		defer os.Remove(name)
		if _, e = tmp.Write(raw); e == nil {
			e = tmp.Sync()
		}
		closeErr := tmp.Close()
		if e != nil {
			return e
		}
		if closeErr != nil {
			return closeErr
		}
		if e = os.Rename(name, policyPath); e != nil {
			return e
		}
		h := sha256.Sum256(raw)
		digest = hex.EncodeToString(h[:])
	}
	choices := []activityChoice{}
	for _, r := range c.Instances {
		name := c.Names[r.IconID]
		if name == "" {
			name = fmt.Sprintf("档期 %d", r.ID)
		}
		if r.NewActivityType == 3 {
			name = fmt.Sprintf("通行证 · %s", r.OpeningTime[:min(10, len(r.OpeningTime))])
		}
		choices = append(choices, activityChoice{r.ID, r.Template(), r.NewActivityType, c.PanelTitle(r, c.HistoryLabel(r, name)), r.OpeningTime, r.ClosingTime, r.SceneBound(), c.CalendarSelectable(r, policy), c.ResourceProblem(r)})
	}
	sort.Slice(choices, func(i, j int) bool { return choices[i].ID > choices[j].ID })
	themes := []map[string]any{}
	ids := []uint32{}
	for id := range c.SceneThemes {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		r := c.SceneThemes[id]
		name := strings.TrimSuffix(filepath.Base(r.AssetPath), ".prefab")
		name = strings.TrimLeft(name, "- ")
		themes = append(themes, map[string]any{"id": id, "name": name, "opening": r.OpeningTime, "closing": r.ClosingTime})
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"policy": policy, "sha256": digest, "choices": choices, "scene_themes": themes, "blessing_tree_count": len(c.BlessTrees), "backup": backup, "path": policyPath, "warning": warning})
}
