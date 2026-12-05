package saveimport

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"os"
	"path/filepath"
)

func bindOfflineWardrobe(c *offlineContext) error {
	raw, err := os.ReadFile(filepath.Join(c.DataPath, "GameplayRules.json"))
	if os.IsNotExist(err) {
		return fmt.Errorf("当前存档尚未启用原版无获取途径的服饰补领")
	}
	if err != nil {
		return err
	}
	var rules gdconf.GameplayRules
	if err = json.Unmarshal(raw, &rules); err != nil {
		return err
	}
	if !rules.WardrobeClaimEnabled {
		return fmt.Errorf("当前存档尚未启用原版无获取途径的服饰补领")
	}
	c.Wardrobe, err = gdconf.ReadWardrobeCatalog(c.Resource)
	if err != nil {
		return err
	}
	h := sha256.New()
	h.Write(c.Fingerprint)
	h.Write(raw)
	if err = json.NewEncoder(h).Encode(c.Wardrobe); err != nil {
		return err
	}
	c.Fingerprint = h.Sum(nil)
	return nil
}
func planOfflineWardrobe(raw []byte, top map[string]json.RawMessage, p *model.Player, c *offlineContext, r *OfflineOptionReport) (*OfflineOptionReport, []byte, error) {
	plan, err := p.PlanWardrobeGrant(c.Wardrobe)
	if err != nil {
		return nil, nil, err
	}
	r.Wardrobe = &plan
	r.NoChange = len(plan.Missing) == 0
	if r.NoChange {
		return r, raw, nil
	}
	outer, err := optionObject(top["item"])
	if err != nil {
		return nil, nil, err
	}
	var item map[string]json.RawMessage
	if err = json.Unmarshal(outer, &item); err != nil {
		return nil, nil, err
	}
	inner, err := optionObject(item["itemFashionMap"])
	if err != nil {
		return nil, nil, err
	}
	changes := map[string]json.RawMessage{}
	for _, id := range plan.Missing {
		stock, e := json.Marshal(model.NewWardrobeStock(id))
		if e != nil {
			return nil, nil, e
		}
		changes[fmt.Sprint(id)] = stock
	}
	inner, err = patchJSONModules(inner, changes)
	if err != nil {
		return nil, nil, err
	}
	outer, err = patchJSONModules(outer, map[string]json.RawMessage{"itemFashionMap": inner})
	if err != nil {
		return nil, nil, err
	}
	after, err := patchJSONModules(raw, map[string]json.RawMessage{"item": outer})
	return r, after, err
}
