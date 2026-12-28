package gdconf

import (
	"encoding/json"
	"fmt"
	"gucooing/lolo/pkg/activitydata"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

// These structures read the preserved client tables; player state never lives
// in this catalog. Instance IDs remain distinct from reusable template IDs.
type ActivityReward = activitydata.ActivityReward
type ActivityDefinition struct {
	ID              uint32
	ActivityID      uint32
	TextID          uint32
	IconID          uint32
	NewActivityType int32
	OpeningTime     string
	ClosingTime     string
	QuestID         uint32
	DialogID        uint32
}

func (r ActivityDefinition) Template() uint32 {
	if r.ActivityID != 0 {
		return r.ActivityID
	}
	return r.ID
}
func (r ActivityDefinition) SceneBound() bool {
	return r.NewActivityType == 4 || r.NewActivityType == 9 || r.NewActivityType == 12 || r.NewActivityType == 13
}

type SignDay struct {
	Days                   uint32
	ActivitySignRewardItem []ActivityReward
}
type SignDefinition struct {
	ID               uint32
	ActivitySignItem []SignDay
}
type TurntableDefinition struct {
	ID                  uint32
	TurntablePoolID     uint32
	CostItemID          uint32
	FirstOneNeedItemNum int64
	OneNeedItemNum      int64
	NewTurntableType    int32
}
type TurntableSlot struct {
	Index     uint32
	ItemID    uint32
	ItemNum   int64
	LimitNum  int32
	Weight    int64
	IsSpecial bool
}
type TurntablePool struct {
	ID                uint32
	TurntablePoolItem []TurntableSlot
}
type PassLevel struct {
	Level            uint32
	Exp              uint32
	BattlePassReward []ActivityReward
}
type PassDefinition struct {
	ID                 uint32
	ShopID             uint32
	MaxExp             uint32
	DayQuestID         uint32
	WeekQuestID        uint32
	SeasonQuestID      uint32
	BattlePassLevelUps []PassLevel
}
type PassQuest struct {
	AchieveID uint32
	Exp       uint32
}
type PassQuestGroup struct {
	ID                   uint32
	BattlePassQuesetItem []PassQuest
}
type ActivityQuestDay struct {
	Days              uint32
	AchieveID         uint32
	ActivityQuestItem []ActivityReward
}
type ActivityQuestDefinition struct {
	ID                        uint32
	ActivityQuestRewardID     uint32
	ActivityQuestAchieveItems []ActivityQuestDay
}
type ActivityProgressReward struct {
	Index            uint32
	ConditionItemID  uint32
	ConditionItemNum int64
	RewardItemID     uint32
	RewardItemNum    int64
}
type ActivityProgressDefinition struct {
	ID                      uint32
	ActivityQuestRewardItem []ActivityProgressReward
}
type RegularDefinition struct {
	ID                 uint32
	DailyPoolID        uint32
	DailyRefreshPoolID uint32
	RandomPoolID       uint32
	PoolID             uint32
	NPCID              uint32
	NpcShopID          uint32
}
type RegularQuest struct {
	AchieveID                     uint32
	Days                          uint32
	ActivityRegularPoolRewardItem []ActivityReward
}
type RegularPool struct {
	ID                      uint32
	ActivityRegularPoolItem []RegularQuest
}
type GiftQuest struct {
	AchieveID               uint32
	AActivityGiftRewardItem []ActivityReward
}
type GiftDefinition struct {
	ID               uint32
	ShopID           uint32
	ActivityGiftItem []GiftQuest
}
type BlessDefinition struct {
	ID                 uint32
	BlessingTreeInfoID uint32
	OpeningTime        string
	ClosingTime        string
	ShopID             uint32
}
type BlessNode struct {
	BoxID           uint32
	RelateBoxID     uint32
	ItemID          uint32
	ItemCount       int64
	RewardItemID    uint32
	RewardItemCount int64
}
type BlessPage struct {
	ID                        uint32
	BlessingTreeInfoGroupInfo []BlessNode
}
type SceneThemeDefinition struct {
	ID          uint32
	AssetPath   string
	OpeningTime string
	ClosingTime string
}
type ActivityPolicy struct {
	EventStarts               map[uint32]int64  `json:"event_starts,omitempty"`
	EventEditions             map[uint32]string `json:"event_editions,omitempty"`
	BossRushSeasonOverride    uint32            `json:"boss_rush_season_override,omitempty"`
	BattlePassSeasonKey       string            `json:"battle_pass_season_key,omitempty"`
	BattlePassMode            string            `json:"battle_pass_mode,omitempty"`
	BattlePassStart           int64             `json:"battle_pass_start,omitempty"`
	BattlePassEnd             int64             `json:"battle_pass_end,omitempty"`
	TieredLoginGifts          []uint32          `json:"tiered_login_gifts,omitempty"`
	AnniversaryWishActivities []uint32          `json:"anniversary_wish_activities,omitempty"`
	Version                   uint32            `json:"version"`
	ShopCalendarVersion       uint32            `json:"shop_calendar_version,omitempty"`
	SceneActivity             uint32            `json:"scene_activity"`
	SceneTheme                uint32            `json:"scene_theme"`
	AllBlessingTrees          bool              `json:"all_blessing_trees"`
	Activities                []uint32          `json:"activities"`
	Turntables                []uint32          `json:"turntables"`
	BattlePass                uint32            `json:"battle_pass"`
	PremiumFree               bool              `json:"premium_free"`
	ChangedAt                 int64             `json:"changed_at,omitempty"`
}
type ActivityCatalog struct {
	InstanceRules   *GameplayRules
	Referrals       map[uint32]ReferralDefinition
	Koi             map[uint32]KoiDefinition
	Sandbags        map[uint32]SandbagDefinition
	BossSeasons     map[uint32]*BossSeason
	Restaurants     map[uint32]*RestaurantConfig
	SceneThemes     map[uint32]SceneThemeDefinition
	AchieveRules    map[uint32]ActivityAchieveRule
	Instances       map[uint32]ActivityDefinition
	Signs           map[uint32]SignDefinition
	Turntables      map[uint32]TurntableDefinition
	TurntablePools  map[uint32]TurntablePool
	Passes          map[uint32]PassDefinition
	PassQuests      map[uint32]PassQuestGroup
	Quests          map[uint32]ActivityQuestDefinition
	ProgressRewards map[uint32]ActivityProgressDefinition
	Regulars        map[uint32]RegularDefinition
	RegularPools    map[uint32]RegularPool
	Gifts           map[uint32]GiftDefinition
	BlessTrees      map[uint32]BlessDefinition
	BlessPages      map[uint32]BlessPage
	Names           map[uint32]string
}

func readActivityRows[T any](dir, file, table string) ([]T, error) {
	data, err := os.ReadFile(filepath.Join(dir, file+".json"))
	if err != nil {
		return nil, err
	}
	var raw map[string]struct{ Datas []T }
	if err = json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	rows, ok := raw[table]
	if !ok {
		return nil, fmt.Errorf("missing activity table %s/%s", file, table)
	}
	return rows.Datas, nil
}
func indexActivityRows[T any](rows []T, id func(T) uint32) map[uint32]T {
	out := map[uint32]T{}
	for _, r := range rows {
		out[id(r)] = r
	}
	return out
}
func LoadActivityCatalog(resource string) (*ActivityCatalog, error) {
	dir := filepath.Join(resource, "Excel")
	c := &ActivityCatalog{Names: map[uint32]string{}}
	achieves, e := readActivityRows[ActivityAchieveRule](dir, "Achieve", "Achieve")
	if e != nil {
		return nil, e
	}
	c.AchieveRules = indexActivityRows(achieves, func(r ActivityAchieveRule) uint32 { return r.ID })
	instances, e := readActivityRows[ActivityDefinition](dir, "Activity", "Activity")
	if e != nil {
		return nil, e
	}
	c.Instances = indexActivityRows(instances, func(r ActivityDefinition) uint32 { return r.ID })
	signs, e := readActivityRows[SignDefinition](dir, "ActivitySign", "ActivitySign")
	if e != nil {
		return nil, e
	}
	c.Signs = indexActivityRows(signs, func(r SignDefinition) uint32 { return r.ID })
	turns, e := readActivityRows[TurntableDefinition](dir, "ActivityTurntable", "ActivityTurntable")
	if e != nil {
		return nil, e
	}
	c.Turntables = indexActivityRows(turns, func(r TurntableDefinition) uint32 { return r.ID })
	pools, e := readActivityRows[TurntablePool](dir, "ActivityTurntable", "TurntablePool")
	if e != nil {
		return nil, e
	}
	c.TurntablePools = indexActivityRows(pools, func(r TurntablePool) uint32 { return r.ID })
	passes, e := readActivityRows[PassDefinition](dir, "BattlePass", "BattlePass")
	if e != nil {
		return nil, e
	}
	c.Passes = indexActivityRows(passes, func(r PassDefinition) uint32 { return r.ID })
	groups, e := readActivityRows[PassQuestGroup](dir, "BattlePass", "BattlePassQueset")
	if e != nil {
		return nil, e
	}
	c.PassQuests = indexActivityRows(groups, func(r PassQuestGroup) uint32 { return r.ID })
	quests, e := readActivityRows[ActivityQuestDefinition](dir, "ActivityQuest", "ActivityQuest")
	if e != nil {
		return nil, e
	}
	c.Quests = indexActivityRows(quests, func(r ActivityQuestDefinition) uint32 { return r.ID })
	progress, e := readActivityRows[ActivityProgressDefinition](dir, "ActivityQuest", "ActivityQuestReward")
	if e != nil {
		return nil, e
	}
	c.ProgressRewards = indexActivityRows(progress, func(r ActivityProgressDefinition) uint32 { return r.ID })
	regular, e := readActivityRows[RegularDefinition](dir, "ActivityRegular", "ActivityRegular")
	if e != nil {
		return nil, e
	}
	c.Regulars = indexActivityRows(regular, func(r RegularDefinition) uint32 { return r.ID })
	rp, e := readActivityRows[RegularPool](dir, "ActivityRegular", "ActivityRegularPool")
	if e != nil {
		return nil, e
	}
	c.RegularPools = indexActivityRows(rp, func(r RegularPool) uint32 { return r.ID })
	gifts, e := readActivityRows[GiftDefinition](dir, "ActivityGift", "ActivityGift")
	if e != nil {
		return nil, e
	}
	c.Gifts = indexActivityRows(gifts, func(r GiftDefinition) uint32 { return r.ID })
	trees, e := readActivityRows[BlessDefinition](dir, "BlessingTree", "BlessingTree")
	if e != nil {
		return nil, e
	}
	c.BlessTrees = indexActivityRows(trees, func(r BlessDefinition) uint32 { return r.ID })
	pages, e := readActivityRows[BlessPage](dir, "BlessingTree", "BlessingTreeInfo")
	if e != nil {
		return nil, e
	}
	c.BlessPages = indexActivityRows(pages, func(r BlessPage) uint32 { return r.ID })
	themes, e := readActivityRows[SceneThemeDefinition](dir, "Scene", "SceneTheme")
	if e != nil {
		return nil, e
	}
	c.SceneThemes = indexActivityRows(themes, func(r SceneThemeDefinition) uint32 { return r.ID })
	var icons struct {
		UIActivity struct {
			Datas []struct {
				ID            uint32
				AssetFullName []string
			}
		}
	}
	if raw, err := os.ReadFile(filepath.Join(dir, "UI.json")); err == nil && json.Unmarshal(raw, &icons) == nil {
		for _, icon := range icons.UIActivity.Datas {
			for _, asset := range icon.AssetFullName {
				parts := strings.Split(asset, "/")
				if len(parts) > 3 && parts[2] == "activity" && parts[3] != "" {
					c.Names[icon.ID] = parts[3]
					break
				}
			}
		}
	}
	c.BossSeasons, e = loadBossSeasons(dir)
	if e != nil {
		return nil, e
	}
	koi, e := readActivityRows[KoiDefinition](dir, "ActivityJinli", "Jinli")
	if e != nil {
		return nil, e
	}
	c.Koi = indexActivityRows(koi, func(k KoiDefinition) uint32 { return k.ID })
	if e = c.loadReferrals(dir); e != nil {
		return nil, e
	}
	c.Sandbags, e = loadSandbags(dir)
	if e != nil {
		return nil, e
	}
	c.Restaurants, e = loadRestaurants(dir)
	if e != nil {
		return nil, e
	}
	return c, nil
}
func DefaultActivityPolicy() *ActivityPolicy {
	return &ActivityPolicy{Version: 1, PremiumFree: true, AllBlessingTrees: true, Activities: []uint32{}, Turntables: []uint32{}}
}

// DefaultPolicy selects the first local pass only if the installed catalog supports it.
// An explicit battle_pass in the instance policy replaces this value, including zero.
func (c *ActivityCatalog) DefaultPolicy() *ActivityPolicy {
	p := DefaultActivityPolicy()
	c.MigrateOperatingShopPolicy(p)
	if c != nil {
		r, ok := c.Instances[10000]
		if ok && r.NewActivityType == 3 && len(c.Passes[r.Template()].BattlePassLevelUps) > 0 && c.ActivitySupported(r) {
			p.BattlePass = r.ID
		}
	}
	return p
}

func (c *ActivityCatalog) ValidatePolicy(p *ActivityPolicy) error { return c.validatePolicy(p, false) }
func (c *ActivityCatalog) ValidateStoredPolicy(p *ActivityPolicy) error {
	return c.validatePolicy(p, true)
}
func (c *ActivityCatalog) validatePolicy(p *ActivityPolicy, stored bool) error {
	if p != nil && p.BossRushSeasonOverride != 0 && c.BossSeasons[p.BossRushSeasonOverride] == nil {
		return fmt.Errorf("invalid Boss Rush season")
	}
	if p != nil && p.SceneTheme != 0 {
		theme, ok := c.SceneThemes[p.SceneTheme]
		if !ok || !strings.HasPrefix(theme.AssetPath, "Assets/Scenes/HomeStage/") {
			return fmt.Errorf("请选择有效的广场布置")
		}
	}
	if p == nil || p.Version != 1 || p.ShopCalendarVersion > 1 || len(p.Activities) > 200 || len(p.Turntables) > 100 {
		return fmt.Errorf("活动配置无效")
	}
	if _, count := restaurantChoice(p.Activities); !stored && count > 1 {
		return fmt.Errorf("咖啡厅、火锅店和年夜饭共用小游戏入口，同一档期只能选择一个餐厅")
	}
	if e := p.validateEditions(c); e != nil {
		return e
	}
	if len(p.BattlePassSeasonKey) > 64 || strings.TrimSpace(p.BattlePassSeasonKey) != p.BattlePassSeasonKey || strings.ContainsAny(p.BattlePassSeasonKey, "\r\n\t") || (p.BattlePassMode != "" && p.BattlePassMode != "resume" && p.BattlePassMode != "new_season") || (p.BattlePassMode == "new_season" && (p.BattlePassSeasonKey == "" || p.BattlePass == 0)) {
		return fmt.Errorf("invalid battle pass edition")
	}
	if p.BattlePassStart < 0 || p.BattlePassEnd < 0 || p.BattlePassEnd > 253402300799 || p.BattlePassStart > 253402300799 || (p.BattlePassEnd > 0 && p.BattlePassEnd <= p.BattlePassStart) || (p.BattlePassMode != "new_season" && (p.BattlePassEnd != 0 || p.BattlePassStart != 0)) {
		return fmt.Errorf("invalid battle pass dates")
	}
	if len(p.AnniversaryWishActivities) > 1 || (len(p.AnniversaryWishActivities) == 1 && (p.AnniversaryWishActivities[0] != 260326131 || c.Instances[260326131].NewActivityType != 4)) {
		return fmt.Errorf("invalid anniversary wish activity")
	}
	giftIDs := map[uint32]bool{}
	for _, id := range p.TieredLoginGifts {
		cfg, ok := c.Gifts[id]
		if !ok || cfg.ShopID == 0 || giftIDs[id] || len(cfg.ActivityGiftItem) == 0 {
			return fmt.Errorf("invalid tiered login gift %d", id)
		}
		for _, tier := range cfg.ActivityGiftItem {
			rule := c.AchieveRules[tier.AchieveID]
			if rule.NewAchieveCondition != 82 || rule.CountParam <= 0 || len(tier.AActivityGiftRewardItem) == 0 {
				return fmt.Errorf("invalid login tier for %d", id)
			}
		}
		giftIDs[id] = true
	}
	seen := map[uint32]bool{}
	if p.SceneActivity != 0 {
		r, ok := c.Instances[p.SceneActivity]
		if !ok || !r.SceneBound() {
			return fmt.Errorf("请选择有效的活动场景档期")
		}
		seen[r.ID] = true
	}
	for _, id := range p.Activities {
		r, ok := c.Instances[id]
		if !ok || r.NewActivityType == 3 || r.NewActivityType == 6 || r.SceneBound() || seen[id] {
			return fmt.Errorf("活动重复或分类不符")
		}
		seen[id] = true
	}
	for _, id := range p.Turntables {
		r, ok := c.Instances[id]
		if !ok || r.NewActivityType != 6 || seen[id] {
			return fmt.Errorf("扭蛋档期无效或重复")
		}
		if _, ok = c.Turntables[r.Template()]; !ok {
			return fmt.Errorf("扭蛋配置缺失")
		}
		seen[id] = true
	}
	if p.BattlePass != 0 {
		r, ok := c.Instances[p.BattlePass]
		if !ok || r.NewActivityType != 3 {
			return fmt.Errorf("请选择有效的通行证档期")
		}
		if _, ok = c.Passes[r.Template()]; !ok {
			return fmt.Errorf("通行证配置缺失")
		}
	}
	for _, r := range c.selected(p) {
		if stored && c.ResourceProblem(r) != "" {
			continue
		}
		if problem := c.ResourceProblem(r); problem != "" {
			return fmt.Errorf("%s（档期%d）", problem, r.ID)
		}
		if !c.SupportedByPolicy(r, p) {
			return fmt.Errorf("该档期包含尚未开放的活动条件：%d", r.ID)
		}
	}
	return nil
}
func (p *ActivityPolicy) Enabled(id uint32) bool {
	if p == nil || id == 0 {
		return false
	}
	if p.SceneActivity == id || p.BattlePass == id {
		return true
	}
	for _, ids := range [][]uint32{p.Activities, p.Turntables} {
		for _, n := range ids {
			if n == id {
				return true
			}
		}
	}
	return false
}
func (c *ActivityCatalog) ResourceProblem(r ActivityDefinition) string {
	rules := c.InstanceRules
	if rules == nil {
		rules = GetGameplayRules()
	}
	switch r.NewActivityType {
	case 5:
		if operatingShopID(r) == 0 && c.Restaurants[r.ID] == nil && !c.archivePanel(r) {
			if r.ActivityID == 1 {
				return "原入口指定的映像池已不在当前客户端中，保留原档期"
			}
			return "当前客户端没有可确认的对应菜单入口，保留原档期"
		}
	case 9:
		// An exhibition uses the existing photo protocol only. Never expose a
		// different template or a competitive, reward-bearing event here.
		if r.ID == 8000 || r.ID == 8001 {
			if r.ActivityID != r.ID || r.IconID != r.ID || r.TextID != r.ID*10 || r.QuestID != 0 || r.DialogID != 0 {
				return "历史试展资料不匹配，暂停投稿"
			}
		}
		if !rules.PhotoShareEnabled {
			return "请先在玩法设置中开放照片分享"
		}
	case 8, 10, 11:
		if _, known := c.Referrals[r.Template()]; known && !rules.InviteRecallEnabled {
			return "此实例尚未启用玩家邀请与回归活动"
		}
	case 13:
		if _, known := c.Koi[r.Template()]; known && !rules.KoiEnabled {
			return "此实例尚未启用锦鲤活动"
		}
	}
	if r.NewActivityType == 4 && (r.Template() == 4001 || r.Template() == 5082) && !c.sakuraEntry(r) {
		return "樱花七日任务或奖励表与此档期不匹配"
	}
	if r.NewActivityType == 6 && (r.ID == 260514013 || r.Template() == 7024) && !c.zongyiEntry(r) {
		return "浓浓粽意奖池与此档期不匹配"
	}
	return ""
}

func (c *ActivityCatalog) ResourceWarnings(p *ActivityPolicy) []string {
	var warnings []string
	if p == nil {
		return nil
	}
	if _, count := restaurantChoice(p.Activities); count > 1 {
		warnings = append(warnings, "旧档期选了多个餐厅，共用入口依次优先显示年夜饭、火锅店、咖啡厅。再次保存前请保留一个餐厅。")
	}
	for _, r := range c.selected(p) {
		if problem := c.ResourceProblem(r); problem != "" {
			warnings = append(warnings, fmt.Sprintf("%s（档期%d）。旧活动进度保留，服务器不会下发该入口。", problem, r.ID))
		}
	}
	return warnings
}
func (c *ActivityCatalog) Active(p *ActivityPolicy) []ActivityDefinition {
	return c.ActiveAt(p, time.Now())
}
func (c *ActivityCatalog) ActiveAt(p *ActivityPolicy, now time.Time) []ActivityDefinition {
	out := []ActivityDefinition{}
	for _, r := range c.selected(p) {
		if c.ResourceProblem(r) == "" && p.AvailableAt(r, now) {
			out = append(out, r)
		}
	}
	return out
}
func (c *ActivityCatalog) selected(p *ActivityPolicy) []ActivityDefinition {
	out := []ActivityDefinition{}
	for id, r := range c.Instances {
		if p.Enabled(id) {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

type ActivityTask struct {
	ID    uint32
	Scope string
	Exp   uint32
}

type ActivityAchieveRule struct {
	ID                  uint32
	NewAchieveCondition int32
	CountParam          int32
	Param               []int32
}

func (c *ActivityCatalog) SupportedByPolicy(r ActivityDefinition, p *ActivityPolicy) bool {
	if r.NewActivityType == 2 && p != nil && slices.Contains(p.TieredLoginGifts, r.Template()) {
		cfg, ok := c.Gifts[r.Template()]
		return ok && cfg.ShopID != 0 && c.ResourceProblem(r) == ""
	}
	return c.ActivitySupported(r)
}
func (c *ActivityCatalog) ActivitySupported(r ActivityDefinition) bool {
	if c.ResourceProblem(r) != "" {
		return false
	}
	for _, task := range c.ActivityTasks(r) {
		rule := c.AchieveRules[task.ID]
		if (rule.NewAchieveCondition == 114 || rule.NewAchieveCondition == 169) && !c.LocalSpendEvent(r) {
			return false
		}
	}
	switch r.NewActivityType {
	case 0:
		_, ok := c.Quests[r.Template()]
		return ok
	case 1:
		_, ok := c.Signs[r.Template()]
		return ok
	case 2:
		cfg, ok := c.Gifts[r.Template()]
		return ok && cfg.ShopID == 0
	case 3:
		_, ok := c.Passes[r.Template()]
		return ok
	case 4:
		_, ok := c.Regulars[r.Template()]
		return ok
	case 5:
		return operatingShopID(r) != 0 || c.Restaurants[r.ID] != nil || c.archivePanel(r)
	case 9:
		return (r.ID == 8000 || r.ID == 8001 || r.ID == 8011 || r.ID == 8012 || r.ID == 260815120) && r.Template() == r.ID
	case 6:
		_, ok := c.Turntables[r.Template()]
		return ok
	case 8, 10, 11:
		_, ok := c.Referrals[r.Template()]
		return ok
	case 13:
		_, ok := c.Koi[r.Template()]
		return ok
	case 12:
		_, ok := c.Sandbags[r.Template()]
		return ok
	}
	return false
}
func (c *ActivityCatalog) ActivityTasks(r ActivityDefinition) []ActivityTask {
	tasks := []ActivityTask{}
	switch r.NewActivityType {
	case 0:
		for _, q := range c.Quests[r.Template()].ActivityQuestAchieveItems {
			tasks = append(tasks, ActivityTask{ID: q.AchieveID})
		}
	case 2:
		for _, q := range c.Gifts[r.Template()].ActivityGiftItem {
			tasks = append(tasks, ActivityTask{ID: q.AchieveID})
		}
	case 3:
		p := c.Passes[r.Template()]
		for _, group := range []struct {
			id    uint32
			scope string
		}{{p.DayQuestID, "daily"}, {p.WeekQuestID, "weekly"}, {p.SeasonQuestID, "season"}} {
			for _, q := range c.PassQuests[group.id].BattlePassQuesetItem {
				tasks = append(tasks, ActivityTask{q.AchieveID, group.scope, q.Exp})
			}
		}
	case 4:
		p := c.Regulars[r.Template()]
		for _, group := range []struct {
			id    uint32
			scope string
		}{{p.DailyPoolID, "daily"}, {p.DailyRefreshPoolID, "daily"}, {p.RandomPoolID, "season"}, {p.PoolID, "season"}} {
			for _, q := range c.RegularPools[group.id].ActivityRegularPoolItem {
				tasks = append(tasks, ActivityTask{ID: q.AchieveID, Scope: group.scope})
			}
		}
	}
	return tasks
}
