package model

import (
	"crypto/rand"
	"fmt"
	"gucooing/lolo/db"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"math/big"
	"time"
)

type KoiAccount struct {
	Activity              uint32 `json:"activity"`
	Open, Deadline, Close int64
	PaidFen               int64
	Issued                uint32
	Codes                 []string
	Settled               bool
}
type KoiSeason struct {
	Scope                 string
	ID                    uint32
	Open, Deadline, Close int64
	Config                gdconf.KoiDefinition
}

func CurrentKoiSeason(now time.Time) (KoiSeason, bool, error) {
	var k KoiSeason
	row, cfg, ok := gdconf.KoiCurrent()
	if !ok {
		return k, false, nil
	}
	draw, duration, e := cfg.Intervals(row)
	if e != nil {
		return k, false, e
	}
	policy := gdconf.GetActivityPolicy()
	k.Scope = policy.EventScope(row.ID)
	start, e := db.EventStart(k.Scope, policy.EventStarts[row.ID], now)
	if e != nil {
		return k, false, e
	}
	k.ID, k.Config = row.ID, cfg
	k.Open, k.Deadline, k.Close = start, start+draw, start+duration
	return k, now.Unix() >= k.Open && now.Unix() <= k.Close, nil
}
func (k KoiSeason) Period() db.KoiPeriod {
	return db.KoiPeriod{Scope: k.Scope, Open: k.Open, Deadline: k.Deadline, Close: k.Close}
}
func (p *Player) koiAccount(k KoiSeason) *KoiAccount {
	if p.Koi == nil {
		p.Koi = map[string]*KoiAccount{}
	}
	a := p.Koi[k.Scope]
	if a == nil {
		a = &KoiAccount{Activity: k.ID, Open: k.Open, Deadline: k.Deadline, Close: k.Close}
		p.Koi[k.Scope] = a
	}
	return a
}
func (p *Player) ChargeKoiPurchase(fen int64, now time.Time) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	if fen <= 0 || !gdconf.GetGameplayRules().KoiEnabled {
		return nil, nil, 1
	}
	k, active, err := CurrentKoiSeason(now)
	if err != nil {
		return nil, nil, proto.StatusCode_StatusCode_SysErr
	}
	if !active || now.Unix() > k.Deadline {
		return nil, nil, 1
	}
	a := p.koiAccount(k)
	a.PaidFen = min(int64(4294967295)*100, a.PaidFen+fen)
	entitled := uint32(min(int64(k.Config.Params4), a.PaidFen/(int64(k.Config.Params1)*100)*int64(k.Config.Params3)))
	if entitled <= a.Issued {
		return nil, nil, 1
	}
	n := int64(entitled - a.Issued)
	a.Issued = entitled
	return p.LifeTransaction(nil, []LifeBalance{{ID: k.Config.Params2, Count: n, Tag: proto.EBagItemTag(gdconf.GetItemConfigure(k.Config.Params2).GetNewBagItemTag())}}, nil)
}
func (p *Player) UseKoiNumbers(k KoiSeason, n uint32, now time.Time) ([]string, []*proto.ItemDetail, proto.StatusCode) {
	current, active, err := CurrentKoiSeason(now)
	if err != nil {
		return nil, nil, proto.StatusCode_StatusCode_SysErr
	}
	if !active || k != current || k.ID != 260326180 || n == 0 || n > k.Config.Params4 || now.Unix() > k.Deadline {
		return nil, nil, 3
	}
	base, e := db.ReadAtomicPlayerSnapshots(p.UserId)
	if e != nil {
		return nil, nil, proto.StatusCode_StatusCode_SysErr
	}
	var codes []string
	_, items, status := p.rewardSnapshotWithCommit(func(q *Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		a := q.koiAccount(k)
		if a.Activity != k.ID || a.Open != k.Open || a.Deadline != k.Deadline || a.Close != k.Close || a.Settled || a.Issued > k.Config.Params4 || uint32(len(a.Codes))+n > a.Issued {
			return nil, nil, proto.StatusCode_StatusCode_ItemNotEnough
		}
		for i := uint32(0); i < n; i++ {
			number, err := rand.Int(rand.Reader, big.NewInt(100000000))
			if err != nil {
				return nil, nil, proto.StatusCode_StatusCode_SysErr
			}
			codes = append(codes, fmt.Sprintf("%08d", number.Int64()))
		}
		return q.LifeTransaction(map[uint32]int64{k.Config.Params2: int64(n)}, nil, func() { a.Codes = append(a.Codes, codes...) })
	}, false, func(before, after []byte) error {
		merged, e := mergeKnownPlayerDelta(base[p.UserId], before, after)
		if e != nil {
			return e
		}
		return db.CommitKoiNumbers(p.UserId, k.Period(), now, codes, base[p.UserId], merged)
	})
	if status != 1 {
		return nil, nil, status
	}
	return codes, items, status
}
func (p *Player) SettleKoi(now time.Time) ([]*proto.ItemDetail, proto.StatusCode) {
	if !gdconf.GetGameplayRules().KoiEnabled || len(p.Koi) == 0 {
		return nil, 1
	}
	var expired []string
	for key, account := range p.Koi {
		if account != nil && !account.Settled && account.Close > 0 && now.Unix() > account.Close {
			expired = append(expired, key)
		}
	}
	if len(expired) == 0 {
		return nil, 1
	}
	_, changed, status := p.QuestRewardSnapshot(func(q *Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		var all []*proto.ItemDetail
		for _, key := range expired {
			a := q.Koi[key]
			c := gdconf.GetActivityCatalog()
			row := c.Instances[a.Activity]
			cfg, ok := c.Koi[row.Template()]
			if !ok {
				return nil, nil, 3
			}
			n := int64(a.Issued) - int64(len(a.Codes))
			stock := q.GetItemModel().GetItemBaseInfo(cfg.Params2)
			if stock == nil {
				n = 0
			} else {
				n = min(n, stock.Num)
			}
			a.Settled = true
			if n <= 0 {
				continue
			}
			_, items, code := q.LifeTransaction(map[uint32]int64{cfg.Params2: n}, []LifeBalance{{ID: 102, Count: 10 * n, Tag: proto.EBagItemTag_EBagItemTag_Currency}}, nil)
			if code != 1 {
				return nil, nil, code
			}
			all = append(all, items...)
		}
		return nil, all, 1
	})
	return changed, status
}
