package db

import (
	"errors"
	pb "google.golang.org/protobuf/proto"
	"gorm.io/gorm"
	"gucooing/lolo/protocol/proto"
	"strconv"
	"time"
)

type OFPhotoShare struct {
	Code        int64  `gorm:"primaryKey;autoIncrement"`
	Owner       uint32 `gorm:"index:idx_photo_owner;uniqueIndex:idx_photo_fingerprint"`
	Fingerprint string `gorm:"size:64;uniqueIndex:idx_photo_fingerprint"`
	Activity    uint32 `gorm:"index"`
	Posted      int64  `gorm:"index"`
	Day         string `gorm:"index:idx_photo_owner"`
	Title       string
	Tag1        string
	Tag2        string
	Tag3        string
	Name        string
	Snapshot    []byte
	Likes       uint32
	Favorites   uint32
	Downloads   uint32
	Removed     bool `gorm:"index"`
}
type OFPhotoMedia struct {
	Code int64 `gorm:"primaryKey;autoIncrement:false"`
	File []byte
}
type OFPhotoMark struct {
	Code   int64  `gorm:"primaryKey;autoIncrement:false"`
	Player uint32 `gorm:"primaryKey;index"`
	Liked  bool
	Saved  bool
}

func photoDay(now time.Time) string {
	return now.In(time.FixedZone("CST", 8*3600)).Add(-5 * time.Hour).Format("2006-01-02")
}
func photoVisible(tx *gorm.DB, viewer uint32) *gorm.DB {
	return tx.Model(&OFPhotoShare{}).Where("removed=? AND NOT EXISTS (SELECT 1 FROM of_friend_black b WHERE (b.user_id=? AND b.black_id=of_photo_share.owner) OR (b.user_id=of_photo_share.owner AND b.black_id=?))", false, viewer, viewer)
}
func photoDetail(tx *gorm.DB, viewer uint32, code int64) (*proto.PhotoDetailInfo, error) {
	var p OFPhotoShare
	if e := photoVisible(tx, viewer).Where("code=?", code).Take(&p).Error; e != nil {
		return nil, e
	}
	var d proto.PhotoDetailInfo
	if e := pb.Unmarshal(p.Snapshot, &d); e != nil {
		return nil, e
	}
	d.Code = p.Code
	d.ActivityId = p.Activity
	d.Title = p.Title
	d.Tag1 = p.Tag1
	d.Tag2 = p.Tag2
	d.Tag3 = p.Tag3
	d.LikesTotal = p.Likes
	d.FavoriteTotal = p.Favorites
	d.DyeDownloadTotal = p.Downloads
	var m OFPhotoMark
	if e := tx.Where("code=? AND player=?", code, viewer).Find(&m).Error; e != nil {
		return nil, e
	}
	d.FavoriteStatus = m.Saved
	d.LikesStatus = m.Liked
	return &d, nil
}
func GetPhotoDetail(viewer uint32, code int64) (*proto.PhotoDetailInfo, error) {
	return photoDetail(db, viewer, code)
}
func GetPhotoFile(code int64) ([]byte, error) {
	var r OFPhotoMedia
	e := db.Where("code=?", code).Take(&r).Error
	return r.File, e
}

var errPhotoQuota = errors.New("photo quota exceeded")

func AddPhoto(info *proto.PhotoDetailInfo, file []byte, fingerprint string, normalCap, eventCap, dailyCap uint32, now time.Time) (*proto.PhotoDetailInfo, proto.StatusCode) {
	var result *proto.PhotoDetailInfo
	status := proto.StatusCode_StatusCode_SysErr
	err := db.Transaction(func(tx *gorm.DB) error {
		var prev OFPhotoShare
		err := tx.Where("owner=? AND fingerprint=?", info.PlayerId, fingerprint).Take(&prev).Error
		if err == nil {
			if prev.Removed {
				status = proto.StatusCode_StatusCode_PsNotExist
				return errPhotoQuota
			}
			result, err = photoDetail(tx, info.PlayerId, prev.Code)
			return err
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var count int64
		day := photoDay(now)
		if err = tx.Model(&OFPhotoShare{}).Where("owner=? AND day=?", info.PlayerId, day).Count(&count).Error; err != nil {
			return err
		}
		if count >= int64(dailyCap) {
			status = proto.StatusCode_StatusCode_PsTodayUploadLimit
			return errPhotoQuota
		}
		if err = tx.Model(&OFPhotoShare{}).Where("owner=? AND removed=? AND activity=?", info.PlayerId, false, info.ActivityId).Count(&count).Error; err != nil {
			return err
		}
		cap := normalCap
		if info.ActivityId != 0 {
			cap = eventCap
		}
		if count >= int64(cap) {
			status = proto.StatusCode_StatusCode_PsUploadLimit
			return errPhotoQuota
		}
		raw, err := pb.Marshal(info)
		if err != nil {
			return err
		}
		p := OFPhotoShare{Owner: info.PlayerId, Activity: info.ActivityId, Posted: now.Unix(), Day: day, Fingerprint: fingerprint, Title: info.Title, Tag1: info.Tag1, Tag2: info.Tag2, Tag3: info.Tag3, Name: info.PlayerName, Snapshot: raw}
		if err = tx.Create(&p).Error; err != nil {
			return err
		}
		if err = tx.Create(&OFPhotoMedia{Code: p.Code, File: file}).Error; err != nil {
			return err
		}
		result, err = photoDetail(tx, p.Owner, p.Code)
		return err
	})
	if err != nil {
		return nil, status
	}
	return result, 1
}
func photoPreview(d *proto.PhotoDetailInfo) *proto.PhotoPreviewInfo {
	return &proto.PhotoPreviewInfo{Code: d.Code, PlayerLabel: d.PlayerLabel, PlayerId: d.PlayerId, PlayerName: d.PlayerName, Head: d.Head, Title: d.Title, LikesTotal: d.LikesTotal, LikesStatus: d.LikesStatus, ActivityId: d.ActivityId, Status: d.Status}
}
func SearchPhotoWall(player, active uint32, req *proto.PhotoShareSearchReq, cap, daily, slots uint32, now time.Time) (*proto.PhotoShareSearchRsp, error) {
	rsp := &proto.PhotoShareSearchRsp{Status: 3, UploadMaxNum: slots}
	if req.EndIndex != 0 && req.EndIndex < req.StartIndex || req.SearchType < 0 || req.SearchType > 9 {
		return rsp, nil
	}
	q := photoVisible(db, player)
	order := "posted DESC,code DESC"
	switch req.SearchType {
	case 1, 2:
		q = q.Where("activity=0")
		order = "likes DESC," + order
		if req.SearchType == 1 {
			q = q.Where("day=?", photoDay(now))
		}
	case 4, 5:
		switch req.TextType {
		case 2, 3:
			n, e := strconv.ParseInt(req.Text, 10, 64)
			if e != nil || n <= 0 {
				return rsp, nil
			}
			if req.TextType == 2 {
				q = q.Where("code=?", n)
			} else {
				q = q.Where("owner=? OR owner IN (SELECT user_id FROM of_user WHERE sdk_uid=?)", n, n)
			}
		case 0, 1:
			if req.Text == "" || len(req.Text) > 180 {
				return rsp, nil
			}
			q = q.Where("instr(title,?)>0 OR instr(tag1,?)>0 OR instr(tag2,?)>0 OR instr(name,?)>0", req.Text, req.Text, req.Text, req.Text)
		default:
			return rsp, nil
		}
	case 6:
		q = q.Where("code IN (SELECT code FROM of_photo_mark WHERE player=? AND saved=?)", player, true)
	case 7:
		q = q.Where("owner=?", player)
	case 8, 9:
		q = q.Where("activity=? AND activity>0", active)
		if req.SearchType == 9 {
			order = "(likes+2*favorites+5*downloads) DESC," + order
		}
	default:
		q = q.Where("activity=0")
	}
	var count, used int64
	if e := q.Count(&count).Error; e != nil {
		return nil, e
	}
	if e := db.Model(&OFPhotoShare{}).Where("owner=? AND day=?", player, photoDay(now)).Count(&used).Error; e != nil {
		return nil, e
	}
	rsp.TodayUploadLimit = daily - min(daily, uint32(used))
	rsp.TotalNum = min(uint32(count), cap)
	start := min(req.StartIndex, rsp.TotalNum)
	n := uint32(8)
	if req.EndIndex > req.StartIndex {
		n = min(100, req.EndIndex-req.StartIndex)
	}
	n = min(n, rsp.TotalNum-start)
	var ids []int64
	if n > 0 {
		if e := q.Order(order).Limit(int(n)).Offset(int(start)).Pluck("code", &ids).Error; e != nil {
			return nil, e
		}
	}
	for _, id := range ids {
		d, e := photoDetail(db, player, id)
		if e != nil {
			return nil, e
		}
		p := photoPreview(d)
		if req.SearchType == 8 || req.SearchType == 9 || req.SearchType == 7 && p.ActivityId != 0 {
			rsp.ActivityPhotos = append(rsp.ActivityPhotos, p)
		} else {
			rsp.Photos = append(rsp.Photos, p)
		}
	}
	rsp.EndIndex = start + uint32(len(ids))
	rsp.Status = 1
	return rsp, nil
}
func OperatePhoto(player uint32, req *proto.OperatePhotoShareReq, cap, slots uint32) proto.StatusCode {
	var status proto.StatusCode = 3
	err := db.Transaction(func(tx *gorm.DB) error {
		d, e := photoDetail(tx, player, req.Code)
		if e != nil {
			return e
		}
		if req.ActivityId != 0 && req.ActivityId != d.ActivityId {
			return nil
		}
		row := tx.Model(&OFPhotoShare{}).Where("code=?", req.Code)
		switch op := req.OperateType; op {
		case 5, 6:
			if d.PlayerId != player {
				return nil
			}
			if op == 5 {
				if e := tx.Where("code=?", req.Code).Delete(&OFPhotoMedia{}).Error; e != nil {
					return e
				}
				if e := tx.Where("code=?", req.Code).Delete(&OFPhotoMark{}).Error; e != nil {
					return e
				}
				if e := row.Updates(map[string]any{"removed": true, "snapshot": []byte{}, "title": "", "tag1": "", "tag2": "", "tag3": ""}).Error; e != nil {
					return e
				}
			} else {
				if d.ActivityId == 0 {
					return nil
				}
				var used int64
				if e := tx.Model(&OFPhotoShare{}).Where("owner=? AND activity=0 AND removed=?", player, false).Count(&used).Error; e != nil {
					return e
				}
				if used >= int64(slots) {
					status = proto.StatusCode_StatusCode_PsUploadLimit
					return nil
				}
				if e := row.Updates(map[string]any{"activity": 0, "tag3": ""}).Error; e != nil {
					return e
				}
			}
		case 1, 2, 3, 4:
			mark := OFPhotoMark{Code: req.Code, Player: player}
			if e := tx.Where("code=? AND player=?", req.Code, player).Find(&mark).Error; e != nil {
				return e
			}
			current := mark.Liked
			column := "likes"
			flag := op == 1 || op == 3
			if op >= 3 {
				current = mark.Saved
				column = "favorites"
				if op == 3 && d.PlayerId == player {
					return nil
				}
				if op == 3 && !current {
					var cnt int64
					if e := tx.Model(&OFPhotoMark{}).Where("player=? AND saved=?", player, true).Count(&cnt).Error; e != nil {
						return e
					}
					if cnt >= int64(cap) {
						status = proto.StatusCode_StatusCode_PsFavoriteLimit
						return nil
					}
				}
				mark.Saved = flag
			} else {
				mark.Liked = flag
			}
			if current != flag {
				if e := tx.Save(&mark).Error; e != nil {
					return e
				}
				delta := 1
				if !flag {
					delta = -1
				}
				if e := row.UpdateColumn(column, gorm.Expr(column+" + ?", delta)).Error; e != nil {
					return e
				}
			}
		default:
			return nil
		}
		status = 1
		return nil
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return proto.StatusCode_StatusCode_PsNotExist
	}
	if err != nil {
		return proto.StatusCode_StatusCode_SysErr
	}
	return status
}

// Save the charged edit and player's resulting inventory atomically.
func CommitPhotoChange(player uint32, original *proto.PhotoDetailInfo, labels *[3]string, before, raw []byte) error {
	return PersistAndWait(player, func() error {
		return db.Transaction(func(tx *gorm.DB) error {
			d, e := photoDetail(tx, player, original.Code)
			if e != nil {
				return e
			}
			q := tx.Model(&OFPhotoShare{}).Where("code=?", original.Code)
			if labels != nil {
				if d.PlayerId != player || d.Title != original.Title || d.Tag1 != original.Tag1 || d.Tag2 != original.Tag2 {
					return errors.New("photo changed")
				}
				e = q.Updates(map[string]any{"title": labels[0], "tag1": labels[1], "tag2": labels[2]}).Error
			} else {
				if d.PlayerId == player {
					return errors.New("cannot copy own photo")
				}
				e = q.UpdateColumn("downloads", gorm.Expr("downloads+1")).Error
			}
			if e != nil {
				return e
			}
			return updateRewardSave(tx, player, before, raw)
		})
	})
}
