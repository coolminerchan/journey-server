package game

import (
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"math"
	"math/rand/v2"
)

type rewardResponse interface {
	pb.Message
	GetStatus() proto.StatusCode
}

func (g *Game) runRewardRequest(s *model.Player, msg *alg.GameMsg, rsp rewardResponse, run func()) {
	if cached, replayed := s.LifeActionReplay(msg.PacketId, msg.Body); replayed {
		if cached != nil {
			g.send(s, msg.PacketId, cached)
		} else {
			g.send(s, msg.PacketId, rsp)
		}
		return
	}
	run()
	if rsp.GetStatus() == 1 {
		s.RememberLifeAction(msg.PacketId, msg.Body, rsp)
	}
	g.send(s, msg.PacketId, rsp)
}
func (g *Game) dyeChange(s *model.Player, change func(*model.Player) ([]*proto.ItemDetail, proto.StatusCode)) ([]*proto.ItemDetail, proto.StatusCode) {
	_, items, code := s.QuestRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		dirty, status := change(p)
		return nil, dirty, status
	})
	if code == 1 && len(items) > 0 {
		g.notifyCommittedRewards(s, items)
	}
	return items, code
}

func dyeOutfitArgument(req *proto.GenericGameAReq) (uint32, bool) {
	if len(req.Params) != 1 || len(req.ParamMap) != 0 || req.Params[0] == nil {
		return 0, false
	}
	arg := req.Params[0]
	if (arg.ParamType != proto.CommonParamType_CommonParamType_None && arg.ParamType != proto.CommonParamType_CommonParamType_Int) ||
		arg.IntValue <= 0 || arg.IntValue > math.MaxUint32 || arg.BoolValue || arg.StringValue != "" || arg.FloatValue != 0 || arg.DoubleValue != 0 {
		return 0, false
	}
	return uint32(arg.IntValue), true
}

// The refresh button sends the outfit ID, then reselects the same dye. Keep
// the new picture stable for that follow-up and for replayed requests.
func (g *Game) resetDyePalette(s *model.Player, msg *alg.GameMsg, req *proto.GenericGameAReq) {
	rsp := &proto.GenericGameARsp{Status: proto.StatusCode_StatusCode_BadReq, GenericMsgId: req.GenericMsgId}
	g.runRewardRequest(s, msg, rsp, func() {
		id, ok := dyeOutfitArgument(req)
		if !ok {
			return
		}
		_, rsp.Status = g.dyeChange(s, func(p *model.Player) ([]*proto.ItemDetail, proto.StatusCode) {
			d := p.Wardrobe
			if d == nil || d.Outfit != id || p.OwnedDyeOutfit(id) == nil || d.Picture < 1 || d.Picture > 4 {
				return nil, proto.StatusCode_StatusCode_NotDye
			}
			row := gdconf.DyeItem(d.Dye)
			if row == nil || row.NewDyeType != 0 {
				return nil, proto.StatusCode_StatusCode_RandomDyeStuffNotRandomColor
			}
			if stock := p.GetItemModel().GetItemBaseInfo(d.Dye); stock == nil || stock.Num <= 0 {
				return nil, proto.StatusCode_StatusCode_ItemNotEnough
			}
			d.Picture = 1 + (d.Picture+rand.Uint32N(3))%4
			return nil, proto.StatusCode_StatusCode_Ok
		})
	})
}

// The paid button sends the outfit ID only. Its callback selects the next
// slot in order. An existing, unactivated slot uses OutfitDyeUnlockIndex.
func (g *Game) buyDyeScheme(s *model.Player, msg *alg.GameMsg, req *proto.GenericGameAReq) {
	rsp := &proto.GenericGameARsp{Status: proto.StatusCode_StatusCode_BadReq, GenericMsgId: req.GenericMsgId}
	g.runRewardRequest(s, msg, rsp, func() {
		id, ok := dyeOutfitArgument(req)
		if !ok {
			return
		}
		_, rsp.Status = g.dyeChange(s, func(p *model.Player) ([]*proto.ItemDetail, proto.StatusCode) {
			f := p.OwnedDyeOutfit(id)
			if f == nil || !f.GetDyeScheme(0).GetUnlocked() {
				return nil, proto.StatusCode_StatusCode_NotDye
			}
			limit := model.GiftGlobalLimit("Fashion_ColoringPlan_Count", 0)
			slot := uint32(1)
			for slot < limit && f.GetDyeScheme(slot).GetUnlocked() {
				slot++
			}
			if slot >= limit || f.GetDyeScheme(slot) != nil {
				return nil, proto.StatusCode_StatusCode_BadReq
			}
			id, price, ok := gdconf.DyePrice("Fashion_ColoringPlan_Price")
			if !ok {
				return nil, proto.StatusCode_StatusCode_CfgNotFound
			}
			costs := map[uint32]int64{id: price}
			if id == 102 {
				var stars int64
				if stock := p.GetItemModel().GetItemBaseInfo(id); stock != nil {
					stars = stock.Num
				}
				if stars < 0 {
					return nil, proto.StatusCode_StatusCode_SysErr
				}
				if stars < price {
					delete(costs, id)
					if stars > 0 {
						costs[id] = stars
					}
					costs[108] = price - stars
				}
			}
			_, dirty, code := p.LifeTransaction(costs, nil, nil)
			if code != proto.StatusCode_StatusCode_Ok {
				return nil, code
			}
			f.DyeSchemes[slot] = &model.OutfitDyeScheme{SchemeIndex: slot, IsUnLock: true}
			return append(dirty, f.ItemDetail()), proto.StatusCode_StatusCode_Ok
		})
	})
}

func (g *Game) OutfitDyeUnlockIndex(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.OutfitDyeUnlockIndexReq)
	rsp := &proto.OutfitDyeUnlockIndexRsp{Status: 3}
	g.runRewardRequest(s, msg, rsp, func() {
		_, rsp.Status = g.dyeChange(s, func(p *model.Player) ([]*proto.ItemDetail, proto.StatusCode) {
			f := p.OwnedDyeOutfit(req.OutfitId)
			if f == nil || req.Index >= model.GiftGlobalLimit("Fashion_ColoringPlan_Count", 0) {
				return nil, 3
			}
			slot := f.GetDyeScheme(req.Index)
			if slot == nil {
				return nil, proto.StatusCode_StatusCode_OutfitSchemeIndexNotUnlock
			}
			if slot.GetUnlocked() {
				return nil, proto.StatusCode_StatusCode_OutfitSchemeIndexHasUnlocked
			}
			slot.IsUnLock = true
			return []*proto.ItemDetail{f.ItemDetail()}, proto.StatusCode_StatusCode_Ok
		})
	})
}
func (g *Game) OutfitColorantSelect(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.OutfitColorantSelectReq)
	rsp := &proto.OutfitColorantSelectRsp{Status: 3}
	g.runRewardRequest(s, msg, rsp, func() {
		_, rsp.Status = g.dyeChange(s, func(p *model.Player) ([]*proto.ItemDetail, proto.StatusCode) {
			if p.OwnedDyeOutfit(req.OutfitId) == nil {
				return nil, proto.StatusCode_StatusCode_NotDye
			}
			if req.ColorantItemId != 0 {
				if gdconf.DyeItem(req.ColorantItemId) == nil {
					return nil, proto.StatusCode_StatusCode_CfgNotFound
				}
				if stock := p.GetItemModel().GetItemBaseMap()[req.ColorantItemId]; stock == nil || stock.Num <= 0 {
					return nil, proto.StatusCode_StatusCode_ItemNotEnough
				}
			}
			if p.Wardrobe == nil {
				p.Wardrobe = &model.WardrobeDyes{}
			}
			d := p.Wardrobe
			if d.Outfit != req.OutfitId || d.Dye != req.ColorantItemId || d.Picture < 1 || d.Picture > 4 {
				d.Picture = 1 + rand.Uint32N(4)
				d.Outfit = req.OutfitId
				d.Dye = req.ColorantItemId
			}
			rsp.Param = &proto.OutfitDyeParam{PictureId: d.Picture, Params: make([]float64, 64)}
			for i := 3; i < len(rsp.Param.Params); i += 4 {
				rsp.Param.Params[i] = -0.5
			}
			return nil, 1
		})
		if rsp.Status != 1 {
			rsp.Param = nil
		}
	})
}
func dyeSwatch(d *model.WardrobeDyes, uv float32, i int) (*proto.PosColor, bool) {
	v, ok := gdconf.DyePaletteColor(d.Picture, uv, i)
	return &proto.PosColor{Red: v[0], Green: v[1], Blue: v[2]}, ok
}
func (g *Game) OutfitRandomColor(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.OutfitRandomColorReq)
	rsp := &proto.OutfitRandomColorRsp{Status: 3, OutfitId: req.OutfitId}
	g.runRewardRequest(s, msg, rsp, func() {
		d := s.Wardrobe
		if d == nil || d.Outfit != req.OutfitId {
			return
		}
		row := gdconf.DyeItem(d.Dye)
		if row == nil || row.NewDyeType != 0 {
			return
		}
		if c, ok := dyeSwatch(d, req.Uvy, rand.IntN(5)); ok {
			rsp.PosColor = c
			rsp.Status = 1
		}
	})
}
func dyeRoll(d *model.WardrobeDyes, uv float32, preferred uint32) *proto.PosColor {
	selected := rand.IntN(5)
	if preferred > 0 {
		target := int(preferred) - 1
		if d.Misses >= model.GiftGlobalLimit("Fashion_DyeStuff_Num", 5) || rand.Uint32N(100) < min(100, 20+model.GiftGlobalLimit("Fashion_dye_ProbabilityAdd", 10)) {
			selected = target
		} else {
			selected = rand.IntN(4)
			if selected >= target {
				selected++
			}
		}
		a, _ := dyeSwatch(d, uv, selected)
		b, _ := dyeSwatch(d, uv, target)
		if pb.Equal(a, b) {
			d.Misses = 0
		} else {
			d.Misses++
		}
	}
	c, ok := dyeSwatch(d, uv, selected)
	if !ok {
		return nil
	}
	return c
}
func (g *Game) OutfitDye(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.OutfitDyeReq)
	rsp := &proto.OutfitDyeRsp{Status: 3, OutfitId: req.OutfitId}
	g.runRewardRequest(s, msg, rsp, func() {
		_, rsp.Status = g.dyeChange(s, func(p *model.Player) ([]*proto.ItemDetail, proto.StatusCode) {
			d := p.Wardrobe
			f := p.OwnedDyeOutfit(req.OutfitId)
			if f == nil || d == nil || d.Outfit != req.OutfitId || d.Pending != nil || req.Pos >= 5 || req.AddRateColorIndex > 5 || math.IsNaN(float64(req.Uvy)) || req.Uvy < 0 || req.Uvy > 1 {
				return nil, 3
			}
			if !f.GetDyeScheme(req.SchemeIndex).GetUnlocked() {
				return nil, proto.StatusCode_StatusCode_OutfitSchemeIndexNotUnlock
			}
			cfg := gdconf.DyeItem(d.Dye)
			if cfg == nil {
				return nil, proto.StatusCode_StatusCode_CfgNotFound
			}
			costs := map[uint32]int64{d.Dye: 1}
			var color *proto.PosColor
			switch {
			case req.SpecifyColor != nil:
				c := req.SpecifyColor
				if cfg.NewDyeType != 0 || req.AddRateColorIndex != 0 || max(c.Red, c.Green, c.Blue) > 255 {
					return nil, 3
				}
				id, n, ok := gdconf.DyePrice("Fashion_Customize_Color_Price")
				if !ok {
					return nil, proto.StatusCode_StatusCode_CfgNotFound
				}
				costs[id] += n
				color = pb.Clone(c).(*proto.PosColor)
			case cfg.NewDyeType != 0:
				// The client selects swatch 1 for a single-color dye. Older callers omit it.
				if req.AddRateColorIndex != 0 && !(cfg.NewDyeType == 1 && req.AddRateColorIndex == 1) {
					return nil, 3
				}
				color = &proto.PosColor{Red: uint32(cfg.ColorR), Green: uint32(cfg.ColorG), Blue: uint32(cfg.ColorB)}
			default:
				color = dyeRoll(d, req.Uvy, req.AddRateColorIndex)
				if color == nil {
					return nil, 3
				}
			}
			_, dirty, code := p.LifeTransaction(costs, nil, nil)
			if code != 1 {
				return nil, code
			}
			// Count the paid dye roll once, independently of keeping the color.
			p.RecordActivityEvent(int32(proto.EAchieveCondition_EAchieveCondition_FashionStainNum), req.OutfitId, 1)
			color.Pos = req.Pos
			d.Pending = &proto.UnSaveOutfitDyeScheme{OutfitId: req.OutfitId, SchemeIndex: req.SchemeIndex, Pos: req.Pos, DyeItemId: d.Dye, Color: color}
			rsp.PosColor = color
			rsp.TotalGuaranteeDyeNum = d.Misses
			return dirty, 1
		})
		if rsp.Status != 1 {
			rsp.PosColor = nil
		}
	})
}
func (g *Game) OutFitDyeSave(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.OutFitDyeSaveReq)
	rsp := &proto.OutFitDyeSaveRsp{Status: 3, SchemeIndex: req.SchemeIndex, IsSaveDyeResult: req.IsSaveDyeResult}
	g.runRewardRequest(s, msg, rsp, func() {
		rsp.Items, rsp.Status = g.dyeChange(s, func(p *model.Player) ([]*proto.ItemDetail, proto.StatusCode) {
			if p.Wardrobe == nil {
				return nil, proto.StatusCode_StatusCode_NotDye
			}
			d := p.Wardrobe.Pending
			if d == nil || d.Color == nil || d.OutfitId != req.OutfitId || d.SchemeIndex != req.SchemeIndex || d.Pos != req.Pos {
				return nil, proto.StatusCode_StatusCode_NotDye
			}
			p.Wardrobe.Pending = nil
			if !req.IsSaveDyeResult {
				return nil, 1
			}
			f := p.OwnedDyeOutfit(req.OutfitId)
			if f == nil || !f.GetDyeScheme(req.SchemeIndex).GetUnlocked() {
				return nil, proto.StatusCode_StatusCode_OutfitSchemeIndexNotUnlock
			}
			f.GetDyeScheme(req.SchemeIndex).SetColor(d.Color)
			rsp.PosColor = d.Color
			return []*proto.ItemDetail{f.ItemDetail()}, 1
		})
		if rsp.Status == 1 && req.IsSaveDyeResult {
			g.SceneActionCharacterUpdate(s, proto.SceneActionType_SceneActionType_UpdateFashion)
		} else if rsp.Status != 1 {
			rsp.PosColor = nil
		}
	})
}
func (g *Game) OutfitHideSwitch(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.OutfitHideSwitchReq)
	rsp := &proto.OutfitHideSwitchRsp{Status: 3, CharId: req.CharId}
	g.runRewardRequest(s, msg, rsp, func() {
		_, rsp.Status = g.dyeChange(s, func(p *model.Player) ([]*proto.ItemDetail, proto.StatusCode) {
			actor := p.GetCharacterModel().GetCharacterInfo(req.CharId)
			if actor == nil || req.HideInfo == nil {
				return nil, 3
			}
			preset := actor.GetOutfitPreset(actor.InUseOutfitPresetIndex)
			preset.OutfitHideInfo = &model.OutfitHideInfo{HideOrn: req.HideInfo.HideOrn, HideBraid: req.HideInfo.HideBraid}
			return nil, 1
		})
		if rsp.Status == 1 {
			rsp.HideInfo = pb.Clone(req.HideInfo).(*proto.OutfitHideInfo)
			g.SceneActionCharacterUpdate(s, proto.SceneActionType_SceneActionType_UpdateFashion, req.CharId)
		}
	})
}
