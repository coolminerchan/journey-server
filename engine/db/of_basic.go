package db

import (
	"errors"
	"reflect"
	"time"

	"gucooing/lolo/pkg/cache"
	"gucooing/lolo/protocol/proto"
)

var (
	basicCache = cache.New[uint32, *OFGameBasic](5 * time.Second)
)

type OFGameBasic struct {
	UserId          uint32            `gorm:"primaryKey;not null;index"`
	NickName        string            //  `gorm:"default:'gucooing'"`
	Level           uint32            `gorm:"default:1"`
	Exp             uint32            `gorm:"default:0"`
	Head            uint32            `gorm:"default:41101"`
	LastLoginTime   int64             `gorm:"default:0"`                       // 上次登录时间
	Sex             proto.ESexType    `gorm:"default:0"`                       // 性别
	PhoneBackground uint32            `gorm:"default:8000"`                    // 手机背景
	Sign            string            `gorm:"default:'Lolo-完全免费的开源社交游戏服务端实现'"` // 签名
	CreatedAt       time.Time         `gorm:"autoCreateTime"`
	UpdatedAt       time.Time         `gorm:"autoUpdateTime"`
	Birthday        string            `gorm:"default:''"` // 生日
	IsHideBirthday  bool              `gorm:"default:false"`
	AvatarFrame     uint32            `gorm:"default:0"`      // 头像框
	Pendant         uint32            `gorm:"default:0"`      // 挂坠
	AccountType     proto.AccountType `gorm:"default:0"`      // 账号类型 - 渠道
	CharacterId     uint32            `gorm:"default:101001"` // 队长id
	TeamLeaderBadge uint32            `gorm:"default:5000"`   // 队伍 队长徽章
	HideValue       uint32            `gorm:"default:0"`      // 隐藏信息
}

func GetGameBasicOrCreate(userId uint32) (*OFGameBasic, error) {
	if userId == 0 {
		return nil, errors.New("missing user ID")
	}
	if basic, ok := basicCache.Get(userId); ok {
		return basic, nil
	}
	basic := &OFGameBasic{
		UserId: userId,
	}
	err := db.FirstOrCreate(basic).Error
	if err != nil {
		return nil, err
	}
	basicCache.Set(userId, basic)
	return basic, nil
}

// 获取玩家基础信息
func GetGameBasic(userId uint32) (*OFGameBasic, bool) {
	if userId == 0 {
		return nil, false
	}
	if basic, ok := basicCache.Get(userId); ok {
		return basic, true
	}
	basic := &OFGameBasic{
		UserId: userId,
	}
	err := db.First(basic).Error
	return basic, err == nil
}

// 更新基础信息
func UpGameBasic(userId uint32, fx func(basic *OFGameBasic) bool) error {
	basic, ok := GetGameBasic(userId)
	if !ok {
		return errors.New("玩家不存在")
	}
	before := *basic
	copy := before
	basic = &copy
	if !fx(basic) {
		return nil
	}
	fields := []string{}
	oldValue, newValue := reflect.ValueOf(before), reflect.ValueOf(*basic)
	kind := newValue.Type()
	for i := 0; i < newValue.NumField(); i++ {
		name := kind.Field(i).Name
		if name == "UserId" || name == "CreatedAt" || name == "UpdatedAt" {
			continue
		}
		if !reflect.DeepEqual(oldValue.Field(i).Interface(), newValue.Field(i).Interface()) {
			fields = append(fields, name)
		}
	}
	if len(fields) == 0 {
		return nil
	}
	if err := db.Model(basic).Select(fields).Updates(basic).Error; err != nil {
		return err
	}
	basicCache.Del(userId)
	return nil
}

// FindBasicByNickname returns a unique exact match. Nicknames are not primary keys.
func FindBasicByNickname(name string) (uint32, error) {
	if name == "" {
		return 0, nil
	}
	var ids []uint32
	err := db.Model(&OFGameBasic{}).Where("nick_name = ?", name).Order("user_id").Limit(2).Pluck("user_id", &ids).Error
	if err != nil || len(ids) != 1 {
		return 0, err
	}
	return ids[0], nil
}

func (b *OFGameBasic) PublicBirthday() string {
	if b == nil || b.IsHideBirthday {
		return ""
	}
	return b.Birthday
}
func (b *OFGameBasic) BirthdayToday(now time.Time) bool {
	today := now.In(time.FixedZone("UTC+8", 8*3600))
	for _, layout := range []string{"2006-01-02", "2006-1-2", "2006/1/2", "1/2", "1-2"} {
		if d, err := time.Parse(layout, b.PublicBirthday()); err == nil {
			return d.Month() == today.Month() && d.Day() == today.Day()
		}
	}
	return false
}
