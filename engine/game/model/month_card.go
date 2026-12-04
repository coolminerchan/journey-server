package model

import (
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"math"
	"strconv"
	"strings"
	"time"
)

type LocalMonthCard struct {
	Expires     int64  `json:"expires"`
	ClaimedDays uint32 `json:"claimedDays,omitempty"`
	LastDay     string `json:"lastDay,omitempty"`
}

func localConfigValue(key string) string {
	row := gdconf.GetGlobalConfigConfigure(key)
	if row == nil || len(row.Values) != 1 {
		return ""
	}
	return row.Values[0]
}
func (s *Player) UseMonthCard(count uint32, now time.Time) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	if !gdconf.GetGameplayRules().VirtualMonthCardEnabled {
		return nil, nil, proto.StatusCode_StatusCode_ModuleClose
	}
	limit, err := strconv.ParseInt(localConfigValue("MoonCard_MaxRemainingDay"), 10, 32)
	if err != nil || limit <= 0 {
		return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	if count == 0 || int64(count)*30 > limit {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	base := now.Unix()
	if s.MonthCard != nil {
		base = max(base, s.MonthCard.Expires)
	}
	expiry := base + int64(count)*30*86400
	if expiry > now.Unix()+limit*86400 {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	return s.WorldRewardSnapshot(func(shadow *Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		return shadow.ActivityTransaction(map[uint32]int64{127: int64(count)}, nil, func(p *Player) proto.StatusCode {
			if p.MonthCard == nil {
				p.MonthCard = &LocalMonthCard{}
			}
			p.MonthCard.Expires = expiry
			return 1
		})
	})
}
func (c *LocalMonthCard) ClaimedToday(now time.Time) bool {
	return c != nil && c.LastDay == monthCardDay(now)
}
func monthCardDay(now time.Time) string {
	return now.In(time.FixedZone("UTC+8", 8*3600)).Add(-4 * time.Hour).Format("2006-01-02")
}
func (s *Player) ClaimMonthCard(now time.Time) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	if !gdconf.GetGameplayRules().VirtualMonthCardEnabled {
		return nil, nil, proto.StatusCode_StatusCode_ModuleClose
	}
	if s.MonthCard == nil || s.MonthCard.Expires <= now.Unix() {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	day := monthCardDay(now)
	if s.MonthCard.LastDay >= day || s.MonthCard.ClaimedDays == math.MaxUint32 {
		return nil, nil, proto.StatusCode_StatusCode_MoonCardDaysLimit
	}
	idText, numText, _ := strings.Cut(localConfigValue("MoonCard_Rveryday_Currency"), ":")
	id, e1 := strconv.ParseUint(idText, 10, 32)
	num, e2 := strconv.ParseInt(numText, 10, 64)
	if e1 != nil || e2 != nil || id == 0 || num <= 0 {
		return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	return s.WorldRewardSnapshot(func(shadow *Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		return shadow.ActivityTransaction(nil, []gdconf.ActivityReward{{ItemID: uint32(id), ItemNum: num}}, func(p *Player) proto.StatusCode {
			p.MonthCard.ClaimedDays++
			p.MonthCard.LastDay = day
			return 1
		})
	})
}
