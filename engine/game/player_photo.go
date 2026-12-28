package game

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
)

func validPhotoFile(file []byte) bool {
	if len(file) <= 20 || len(file) > 2<<20 || string(file[:4]) != "RIFF" || string(file[8:12]) != "WEBP" || binary.LittleEndian.Uint32(file[4:8]) != uint32(len(file)-8) {
		return false
	}
	var width, height, cw, ch uint32
	for pos := 12; pos < len(file); {
		if len(file)-pos < 8 {
			return false
		}
		kind := string(file[pos : pos+4])
		n := binary.LittleEndian.Uint32(file[pos+4:])
		pos += 8
		if n > uint32(len(file)-pos) || int(n+n%2) > len(file)-pos {
			return false
		}
		v := file[pos : pos+int(n)]
		pos += int(n + n%2)
		switch kind {
		case "VP8X":
			if n != 10 || cw != 0 || v[0]&2 != 0 {
				return false
			}
			cw = 1 + uint32(v[4]) + uint32(v[5])<<8 + uint32(v[6])<<16
			ch = 1 + uint32(v[7]) + uint32(v[8])<<8 + uint32(v[9])<<16
		case "VP8L":
			if n < 6 || width != 0 || v[0] != 0x2f {
				return false
			}
			bits := binary.LittleEndian.Uint32(v[1:5])
			if bits>>29 != 0 {
				return false
			}
			width = 1 + (bits & 16383)
			height = 1 + ((bits >> 14) & 16383)
		case "VP8 ":
			if n < 11 || width != 0 || v[0]&1 != 0 || string(v[3:6]) != "\x9d\x01\x2a" {
				return false
			}
			width = uint32(binary.LittleEndian.Uint16(v[6:]) & 16383)
			height = uint32(binary.LittleEndian.Uint16(v[8:]) & 16383)
		case "EXIF", "XMP ", "ALPH", "ICCP":
		default:
			return false
		}
	}
	return width > 0 && height > 0 && uint64(width)*uint64(height) <= 4096*4096 && (cw == 0 || (cw == width && ch == height))
}
func photoText(s string, limit uint32) bool {
	return len(s) <= int(limit)*4 && uint32(len(utf16.Encode([]rune(s)))) <= limit && strings.IndexFunc(s, func(c rune) bool { return unicode.IsControl(c) || c == '<' || c == '>' }) < 0
}
func photoLabels(title, a, b string) bool {
	return strings.TrimSpace(title) != "" && photoText(title, model.GiftGlobalLimit("PhotoWall_Title_Length", 60)) && photoText(a, model.GiftGlobalLimit("PhotoWall_Label_Length", 24)) && photoText(b, model.GiftGlobalLimit("PhotoWall_Label_Length", 24))
}
func currentPhotoEvent() uint32 {
	c := gdconf.GetActivityCatalog()
	if c == nil {
		return 0
	}
	var chosen uint32
	for _, r := range c.Active(gdconf.GetActivityPolicy()) {
		if r.NewActivityType == 9 && (chosen == 0 || r.ID < chosen) {
			if _, _, ok := activeActivity(r.ID, 9); ok {
				chosen = r.ID
			}
		}
	}
	return chosen
}
func photoAppearance(s *model.Player, req *proto.UploadPhotoShareReq, now time.Time) *proto.PhotoDetailInfo {
	actor := s.GetCharacterModel().GetCharacterInfo(s.GetTeamModel().GetTeamInfo().Char1)
	if actor == nil {
		return nil
	}
	bi, ok := db.GetGameBasic(s.UserId)
	if !ok {
		return nil
	}
	d := &proto.PhotoDetailInfo{PlayerId: s.UserId, PlayerLabel: s.PlayerLabel(), Head: bi.Head, PlayerName: bi.NickName, UploadTime: now.Unix(), CharacterId: actor.CharacterId, Title: req.Title, Tag1: req.Tag1, Tag2: req.Tag2, Tag3: req.Tag3, Status: proto.AuditStatus_AuditStatus_Success, Badge: actor.GetPbCharacterAppearance().GetBadge()}
	if d.Badge == 0 {
		d.Badge = 5000
	}
	if req.CameraParam != nil {
		d.CameraParam = pb.Clone(req.CameraParam).(*proto.CameraParameters)
	}
	outfit := actor.GetOutfitPreset(actor.InUseOutfitPresetIndex)
	for _, kv := range [][2]uint32{{outfit.Hat, outfit.HatDyeSchemeIndex}, {outfit.Hair, outfit.HairDyeSchemeIndex}, {outfit.Clothes, outfit.ClothesDyeSchemeIndex}, {outfit.Ornament, outfit.OrnamentDyeSchemeIndex}, {outfit.PendTop, outfit.PendTopDyeSchemeIndex}, {outfit.PendChest, outfit.PendChestDyeSchemeIndex}, {outfit.PendPelvis, outfit.PendPelvisDyeSchemeIndex}, {outfit.PendUpFace, outfit.PendUpFaceDyeSchemeIndex}, {outfit.PendDownFace, outfit.PendDownFaceDyeSchemeIndex}, {outfit.PendLeftHand, outfit.PendLeftHandDyeSchemeIndex}, {outfit.PendRightHand, outfit.PendRightHandDyeSchemeIndex}, {outfit.PendLeftFoot, outfit.PendLeftFootDyeSchemeIndex}, {outfit.PendRightFoot, outfit.PendRightFootDyeSchemeIndex}} {
		if kv[0] == 0 {
			continue
		}
		d.OutfitIds = append(d.OutfitIds, kv[0])
		if f := s.OwnedDyeOutfit(kv[0]); f != nil {
			if scheme := f.GetDyeScheme(kv[1]); scheme.GetUnlocked() {
				d.Outfits = append(d.Outfits, &proto.PhotoShareOutfit{OutfitId: kv[0], DyeSchemes: scheme.OutfitDyeScheme()})
			}
		}
	}
	if e := actor.GetEquipmentPreset(actor.InUseEquipmentPresetIndex); e != nil {
		if w := s.GetItemModel().GetItemWeaponInfo(e.WeaponInstanceId); w != nil {
			d.WeaponId = w.WeaponId
		}
	}
	return d
}
func (g *Game) UploadPhotoShare(s *model.Player, msg *alg.GameMsg) {
	r := msg.Body.(*proto.UploadPhotoShareReq)
	rsp := &proto.UploadPhotoShareRsp{Status: 3}
	g.runRewardRequest(s, msg, rsp, func() {
		if !gdconf.GetGameplayRules().PhotoShareEnabled {
			rsp.Status = proto.StatusCode_StatusCode_ModuleClose
			return
		}
		if !photoLabels(r.Title, r.Tag1, r.Tag2) || !photoText(r.Tag3, 24) || !validPhotoFile(r.File) || pb.Size(r.CameraParam) > 4096 {
			return
		}
		now := time.Now()
		d := photoAppearance(s, r, now)
		if d == nil {
			return
		}
		if r.IsActivity {
			d.ActivityId = currentPhotoEvent()
			if d.ActivityId == 0 {
				rsp.Status = proto.StatusCode_StatusCode_PsActivityNotOpen
				return
			}
		}
		raw, e := pb.MarshalOptions{Deterministic: true}.Marshal(r)
		if e != nil {
			return
		}
		// The upload request carries a flag but not an event ID. Scope its
		// retry key to the actual period, retaining normal-photo compatibility.
		if d.ActivityId != 0 {
			raw = binary.BigEndian.AppendUint32(raw, d.ActivityId)
		}
		sum := sha256.Sum256(raw)
		rsp.Info, rsp.Status = db.AddPhoto(d, r.File, hex.EncodeToString(sum[:]), model.GiftGlobalLimit("PhotoWall_Share_Num", 10), model.GiftGlobalLimit("PhotoWall_ActivityPhoto_MaxNum", 2), model.GiftGlobalLimit("PhotoWall_Daily_Limit", 20), now)
	})
}
func (g *Game) PhotoShareSearch(s *model.Player, msg *alg.GameMsg) {
	r := msg.Body.(*proto.PhotoShareSearchReq)
	rsp := &proto.PhotoShareSearchRsp{Status: proto.StatusCode_StatusCode_ModuleClose}
	if gdconf.GetGameplayRules().PhotoShareEnabled {
		cap := model.GiftGlobalLimit("PhotoWall_Find_MaxNum", 100)
		switch r.SearchType {
		case 1, 2, 9:
			cap = model.GiftGlobalLimit("PhotoWall_Rank_MaxNum", 100)
		case 6:
			cap = model.GiftGlobalLimit("PhotoWall_Collect_MaxNum", 300)
		}
		result, err := db.SearchPhotoWall(s.UserId, currentPhotoEvent(), r, cap, model.GiftGlobalLimit("PhotoWall_Daily_Limit", 20), model.GiftGlobalLimit("PhotoWall_Share_Num", 10), time.Now())
		if err != nil {
			rsp.Status = proto.StatusCode_StatusCode_SysErr
		} else {
			rsp = result
		}
	}
	g.send(s, msg.PacketId, rsp)
}
func (g *Game) PhotoShareDetail(s *model.Player, msg *alg.GameMsg) {
	r := msg.Body.(*proto.PhotoShareDetailReq)
	rsp := &proto.PhotoShareDetailRsp{Status: proto.StatusCode_StatusCode_ModuleClose}
	if gdconf.GetGameplayRules().PhotoShareEnabled {
		info, e := db.GetPhotoDetail(s.UserId, r.Code)
		if e != nil {
			rsp.Status = proto.StatusCode_StatusCode_PsNotExist
		} else {
			rsp.Info = info
			rsp.Status = 1
		}
	}
	g.send(s, msg.PacketId, rsp)
}
func (g *Game) OperatePhotoShare(s *model.Player, msg *alg.GameMsg) {
	r := msg.Body.(*proto.OperatePhotoShareReq)
	rsp := &proto.OperatePhotoShareRsp{Status: 3, Code: r.Code}
	g.runRewardRequest(s, msg, rsp, func() {
		if !gdconf.GetGameplayRules().PhotoShareEnabled {
			rsp.Status = proto.StatusCode_StatusCode_ModuleClose
			return
		}
		rsp.Status = db.OperatePhoto(s.UserId, r, model.GiftGlobalLimit("PhotoWall_Collect_MaxNum", 300), model.GiftGlobalLimit("PhotoWall_Share_Num", 10))
	})
}
func (g *Game) ChangePhotoShareTitle(s *model.Player, msg *alg.GameMsg) {
	r := msg.Body.(*proto.ChangePhotoShareTitleReq)
	rsp := &proto.ChangePhotoShareTitleRsp{Status: 3}
	g.runRewardRequest(s, msg, rsp, func() {
		if !gdconf.GetGameplayRules().PhotoShareEnabled {
			rsp.Status = proto.StatusCode_StatusCode_ModuleClose
			return
		}
		if !photoLabels(r.Title, r.Tag1, r.Tag2) {
			return
		}
		d, e := db.GetPhotoDetail(s.UserId, r.Code)
		if e != nil || d.PlayerId != s.UserId {
			return
		}
		rsp.Status = 1
		labels := [3]string{r.Title, r.Tag1, r.Tag2}
		if labels != [3]string{d.Title, d.Tag1, d.Tag2} {
			items, status := s.SavePhotoEdit(d, &labels, nil, 0)
			rsp.Status = status
			if status == 1 {
				g.notifyCommittedRewards(s, items)
			}
		}
		if rsp.Status == 1 {
			rsp.Title = r.Title
			rsp.Tag1 = r.Tag1
			rsp.Tag2 = r.Tag2
		}
	})
}
func (g *Game) PhotoShareCopyFashionDye(s *model.Player, msg *alg.GameMsg) {
	r := msg.Body.(*proto.PhotoShareCopyFashionDyeReq)
	rsp := &proto.PhotoShareCopyFashionDyeRsp{Status: 3}
	g.runRewardRequest(s, msg, rsp, func() {
		if !gdconf.GetGameplayRules().PhotoShareEnabled {
			rsp.Status = proto.StatusCode_StatusCode_ModuleClose
			return
		}
		d, e := db.GetPhotoDetail(s.UserId, r.Code)
		if e != nil || d.PlayerId == s.UserId || r.Outfit == nil || r.Outfit.DyeSchemes == nil || r.ActivityId != 0 && r.ActivityId != d.ActivityId {
			return
		}
		for _, src := range d.Outfits {
			if src.OutfitId != r.Outfit.OutfitId || len(src.DyeSchemes.GetColors()) == 0 {
				continue
			}
			dest := r.Outfit.DyeSchemes
			if len(dest.Colors) > 0 && !pb.Equal(&proto.OutfitDyeScheme{Colors: dest.Colors}, &proto.OutfitDyeScheme{Colors: src.DyeSchemes.Colors}) {
				return
			}
			own := s.OwnedDyeOutfit(src.OutfitId)
			if own == nil || !own.GetDyeScheme(dest.SchemeIndex).GetUnlocked() {
				rsp.Status = proto.StatusCode_StatusCode_OutfitSchemeIndexNotUnlock
				return
			}
			if pb.Equal(&proto.OutfitDyeScheme{Colors: own.GetDyeScheme(dest.SchemeIndex).Colors.PosColor()}, &proto.OutfitDyeScheme{Colors: src.DyeSchemes.Colors}) {
				rsp.Status = 1
				return
			}
			items, status := s.SavePhotoEdit(d, nil, src, dest.SchemeIndex)
			rsp.Status = status
			if status == 1 {
				g.notifyCommittedRewards(s, items)
				g.SceneActionCharacterUpdate(s, proto.SceneActionType_SceneActionType_UpdateFashion)
			}
			return
		}
		rsp.Status = proto.StatusCode_StatusCode_NotDye
	})
}
