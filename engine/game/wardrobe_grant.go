package game

import (
	"fmt"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
)

type WardrobeGrantPreview struct {
	model.WardrobeGrantPlan
	SHA string `json:"sha256"`
}

func (g *Game) wardrobeGrant(p *model.Player, apply bool, digest string) (WardrobeGrantPreview, error) {
	var preview WardrobeGrantPreview
	if !gdconf.GetGameplayRules().WardrobeClaimEnabled {
		return preview, fmt.Errorf("当前实例尚未启用服饰补领")
	}
	return g.applyWardrobe(p, apply, &digest)
}

// The single-player preview requires a matching digest. A server bulk grant
// plans on the game loop at delivery time, using the player's current wardrobe.
func (g *Game) applyWardrobe(p *model.Player, apply bool, digest *string) (WardrobeGrantPreview, error) {
	var preview WardrobeGrantPreview
	catalog := gdconf.GetWardrobeCatalog()
	plan, err := p.PlanWardrobeGrant(catalog)
	if err != nil {
		return preview, err
	}
	preview = WardrobeGrantPreview{plan, plan.Digest(p.UserId)}
	if !apply {
		return preview, nil
	}
	if digest != nil && *digest != preview.SHA {
		return preview, fmt.Errorf("角色或衣橱已变化，请重新预览")
	}
	if len(plan.Missing) == 0 {
		return preview, nil
	}
	_, status := g.dyeChange(p, func(copy *model.Player) ([]*proto.ItemDetail, proto.StatusCode) {
		checked, e := copy.PlanWardrobeGrant(catalog)
		if e != nil || checked.Digest(p.UserId) != preview.SHA {
			return nil, 3
		}
		items := make([]*proto.ItemDetail, 0, len(checked.Missing))
		wardrobe := copy.GetItemModel().GetItemFashionMap()
		for _, id := range checked.Missing {
			stock := model.NewWardrobeStock(id)
			wardrobe[id] = stock
			items = append(items, stock.ItemDetail())
		}
		return items, 1
	})
	if status != 1 {
		return preview, fmt.Errorf("服饰补领未保存，请重新预览")
	}
	return preview, nil
}
