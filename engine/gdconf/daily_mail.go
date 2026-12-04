package gdconf

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Shared/default policy is disabled. The private server overlay alone enables
// this user-authorized test supply; it is never official compensation.
type DailyMailPolicy struct {
	Version     int32  `json:"version"`
	Enabled     bool   `json:"enabled"`
	Source      string `json:"source"`
	Timezone    string `json:"timezone"`
	ItemID      uint32 `json:"item_id"`
	Amount      int64  `json:"amount"`
	OverdueDays uint32 `json:"overdue_days"`
	Sender      string `json:"sender"`
	Title       string `json:"title"`
	Content     string `json:"content"`
}

func (g *GameConfig) loadDailyMailPolicy() error {
	raw, err := os.ReadFile(filepath.Join(g.configPath, "DailyMailPolicy.json"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(raw) > 16384 {
		return fmt.Errorf("daily mail policy is too large")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var policy DailyMailPolicy
	if err = decoder.Decode(&policy); err != nil {
		return err
	}
	var extra any
	item := g.Excel.Item.ItemMap[108]
	if decoder.Decode(&extra) != io.EOF || policy.Version != 1 || policy.Source != "user-authorized/local" || policy.Timezone != "Asia/Shanghai" || policy.ItemID != 108 || policy.Amount < 1 || policy.Amount > 1000000 || policy.OverdueDays != 30 || policy.Sender != "Journey测试服" || len(policy.Title) == 0 || len(policy.Title) > 256 || len(policy.Content) == 0 || len(policy.Content) > 8192 || item == nil {
		return fmt.Errorf("invalid local daily mail policy")
	}
	g.DailyMail = &policy
	return nil
}

func GetDailyMailPolicy() *DailyMailPolicy {
	if cc == nil {
		return nil
	}
	return cc.DailyMail
}
