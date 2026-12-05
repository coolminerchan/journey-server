package game

import (
	"crypto/sha256"
	"encoding/hex"
	pb "google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"slices"
	"time"
)

func bossSeason(id uint32, now time.Time) (*gdconf.BossSeason, bool) {
	return gdconf.GetActivityCatalog().BossWindow(id, now.Unix(), gdconf.GetActivityPolicy())
}
func expireBoss(s *model.Player, season *gdconf.BossSeason, now time.Time) proto.StatusCode {
	r := s.BossRush[season.ID]
	if r == nil || r.Info == nil || r.Info.ChallengeEndTime == 0 || now.Unix() < r.Info.ChallengeEndTime {
		return 1
	}
	_, _, code := s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		p.BossSeason(season).Finish()
		return nil, nil, 1
	})
	return code
}
func (g *Game) BossRushInfo(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.BossRushInfoReq)
	rsp := &proto.BossRushInfoRsp{Status: 1}
	defer g.send(s, msg.PacketId, rsp)
	now := time.Now()
	cfg, _ := bossSeason(req.SeasonId, now)
	if cfg == nil {
		if req.SeasonId != 0 {
			rsp.Status = proto.StatusCode_StatusCode_CfgNotFound
		}
		return
	}
	if rsp.Status = expireBoss(s, cfg, now); rsp.Status != 1 {
		return
	}
	old := s.BossRush[cfg.ID]
	if old == nil || old.Info == nil {
		old = model.NewBossSeason(cfg)
	}
	rsp.Info = pb.Clone(old.Info).(*proto.BossRushInfo)
	rsp.Info.StartTime, rsp.Info.EndTime, rsp.Info.ShowRankTime = cfg.Start*1000, cfg.End*1000, cfg.RankAt*1000
}

type bossRequest interface {
	pb.Message
	GetSeasonId() uint32
}

func (g *Game) BossRushAction(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(bossRequest)
	id := req.GetSeasonId()
	bad := proto.StatusCode_StatusCode_BadReq
	var rsp pb.Message
	var status *proto.StatusCode
	switch req.(type) {
	case *proto.BossRushStartChallengeReq:
		v := &proto.BossRushStartChallengeRsp{SeasonId: id}
		rsp, status = v, &v.Status
	case *proto.BossRushEnterStageReq:
		v := &proto.BossRushEnterStageRsp{SeasonId: id}
		rsp, status = v, &v.Status
	case *proto.BossRushStartBattleReq:
		v := &proto.BossRushStartBattleRsp{SeasonId: id}
		rsp, status = v, &v.Status
	case *proto.BossRushLeaveStageReq:
		v := &proto.BossRushLeaveStageRsp{}
		rsp, status = v, &v.Status
	case *proto.BossRushTerminateChallengeReq:
		v := &proto.BossRushTerminateChallengeRsp{SeasonId: id}
		rsp, status = v, &v.Status
	case *proto.BossRushQuestRewardReq:
		v := &proto.BossRushQuestRewardRsp{SeasonId: id}
		rsp, status = v, &v.Status
	default:
		return
	}
	*status = bad
	if g.mpReplay(s, msg, rsp) {
		return
	}
	defer g.mpActionReply(s, msg, rsp)
	now := time.Now()
	cfg, open := bossSeason(id, now)
	if id == 0 || cfg == nil {
		return
	}
	if *status = expireBoss(s, cfg, now); *status != 1 {
		return
	}
	var delta []*proto.ItemDetail
	var granted []*proto.ItemDetail
	granted, delta, *status = s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		rec := p.BossSeason(cfg)
		i := rec.Info
		reqStart, starting := req.(*proto.BossRushStartChallengeReq)
		if starting {
			if !open || reqStart.StageIndex < 0 || int(reqStart.StageIndex) >= len(cfg.Stages) || int(reqStart.StageIndex) >= len(i.StageInfos) {
				return nil, nil, bad
			}
			stage := cfg.Stages[reqStart.StageIndex]
			d := gdconf.GetDungeonConfigure(stage.DungeonID)
			if now.Unix() < cfg.Start+int64(stage.BeginDay-1)*86400 || d == nil || int32(progressLevel(p)) < d.NeedPlayerLevel {
				return nil, nil, bad
			}
			if i.ChallengeEndTime != 0 && i.CurrentStageIndex != reqStart.StageIndex {
				return nil, nil, proto.StatusCode_StatusCode_ChallengeNotEnd
			}
			var changed []*proto.ItemDetail
			if i.ChallengeEndTime == 0 {
				if cfg.BattleCostItem != 0 {
					_, items, code := p.ActivityTransaction(map[uint32]int64{cfg.BattleCostItem: 1}, nil, nil)
					if code != 1 {
						return nil, nil, code
					}
					changed = items
				}
				rec = p.BossSeason(cfg)
				i = rec.Info
				i.CurrentStageIndex = reqStart.StageIndex
				i.ChallengeEndTime = min(now.Unix()+int64(cfg.BattleTime), cfg.End)
				i.UsedCharacters = nil
				rec.Phase = "ready"
				rec.Checkpoint = nil
				rec.LastResult = nil
				rec.LastDigest = ""
			}
			rsp.(*proto.BossRushStartChallengeRsp).StageInfo = i.StageInfos[reqStart.StageIndex]
			return nil, changed, 1
		}
		switch v := req.(type) {
		case *proto.BossRushQuestRewardReq:
			for _, goal := range cfg.Goals {
				if goal.AchieveID != v.AchieveId {
					continue
				}
				a := gdconf.GetAchieveConfigure(goal.AchieveID)
				if a == nil || a.NewAchieveCondition != 178 || a.CountParam <= 0 {
					return nil, nil, bad
				}
				if rec.Claims[goal.AchieveID] {
					return nil, nil, proto.StatusCode_StatusCode_RepeatGetReward
				}
				if i.BestTotalScore < uint64(a.CountParam) {
					return nil, nil, proto.StatusCode_StatusCode_QuestNotFinish
				}
				rewards, ok := questRewardPool(goal.RewardID, progressLevel(p))
				if !ok {
					return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
				}
				rsp.(*proto.BossRushQuestRewardRsp).AchieveId = v.AchieveId
				return p.ActivityTransaction(nil, rewards, func(next *model.Player) proto.StatusCode {
					rr := next.BossSeason(cfg)
					if rr.Claims == nil {
						rr.Claims = map[uint32]bool{}
					}
					rr.Claims[goal.AchieveID] = true
					return 1
				})
			}
			return nil, nil, bad
		case *proto.BossRushTerminateChallengeReq:
			if i.ChallengeEndTime == 0 && rec.Phase != "idle" {
				return nil, nil, proto.StatusCode_StatusCode_ChallengeNotStart
			}
			if i.ChallengeEndTime != 0 {
				rec.Finish()
			}
			return nil, nil, 1
		case *proto.BossRushLeaveStageReq:
			if rec.LastResult != nil && bossDigest(v) == rec.LastDigest {
				pb.Merge(rsp, rec.LastResult)
				return nil, nil, 1
			}
		}
		index := i.CurrentStageIndex
		if !open || i.ChallengeEndTime <= now.Unix() || index < 0 || int(index) >= len(i.StageInfos) || int(index) >= len(cfg.Stages) {
			return nil, nil, proto.StatusCode_StatusCode_ChallengeNotStart
		}
		stage := i.StageInfos[index]
		if stage == nil {
			return nil, nil, bad
		}
		rule := cfg.Stages[index]
		d := gdconf.GetDungeonConfigure(rule.DungeonID)
		if d == nil {
			return nil, nil, bad
		}
		switch v := req.(type) {
		case *proto.BossRushEnterStageReq:
			members := v.Characters
			if rec.Phase == "entered" || rec.Phase == "fighting" {
				if len(stage.Teams) == 0 || !slices.Equal(members, stage.Teams[len(stage.Teams)-1].Characters) {
					return nil, nil, proto.StatusCode_StatusCode_ChallengeNotEnd
				}
			} else {
				if rec.Phase != "ready" || len(members) == 0 || len(members) > int(d.UseCharacterMaxNumber) {
					return nil, nil, bad
				}
				for n, cid := range members {
					if cid == 0 || p.GetCharacterModel().GetCharacterInfo(cid) == nil || slices.Contains(members[:n], cid) || slices.Contains(i.UsedCharacters, cid) {
						return nil, nil, bad
					}
				}
				stage.Teams = append(stage.Teams, &proto.BossRushSeasonDetailStageTeam{Characters: slices.Clone(members)})
				i.UsedCharacters = append(i.UsedCharacters, members...)
				rec.Phase = "entered"
				rec.LastResult = nil
				rec.LastDigest = ""
			}
			vout := rsp.(*proto.BossRushEnterStageRsp)
			vout.BattleInfo = &proto.BossRushStageBattleInfo{StageIndex: index}
			if rec.Checkpoint != nil {
				vout.BattleInfo = rec.Checkpoint
			}
		case *proto.BossRushStartBattleReq:
			if rec.Phase == "entered" {
				rec.Phase = "fighting"
				rec.StartedMS = now.UnixMilli()
			}
			if rec.Phase != "fighting" {
				return nil, nil, proto.StatusCode_StatusCode_ChallengeNotStart
			}
			r := rsp.(*proto.BossRushStartBattleRsp)
			r.StageIndex = index
			r.BattleStartTime = rec.StartedMS
		case *proto.BossRushLeaveStageReq:
			if rec.Phase != "fighting" || len(stage.Teams) == 0 {
				return nil, nil, proto.StatusCode_StatusCode_ChallengeNotStart
			}
			if stage.TotalDamageHp > rule.MaxHP || (v.TotalDamageHp > rule.MaxHP && !finishedBossCheckpoint(rec.Checkpoint, v.BattleInfo)) {
				return nil, nil, bad
			}
			if cp := v.BattleInfo; cp != nil {
				if cp.StageIndex != index || len(cp.Monsters) > 64 {
					return nil, nil, bad
				}
				seen := map[uint32]bool{}
				for _, m := range cp.Monsters {
					if m == nil || m.MonsterId == 0 || seen[m.MonsterId] || uint64(m.RemainHp) > rule.MaxHP {
						return nil, nil, bad
					}
					seen[m.MonsterId] = true
				}
				rec.Checkpoint = cp
			}
			elapsed := min(max(now.UnixMilli()-rec.StartedMS, 0), int64(d.FightTime)*1000)
			damage := min(v.TotalDamageHp, rule.MaxHP-stage.TotalDamageHp)
			team := stage.Teams[len(stage.Teams)-1]
			team.TotalConsumeTime = elapsed
			team.TotalDamageHp = damage
			stage.TotalDamageHp += damage
			stage.TotalScore += damage
			stage.TotalConsumeTime += elapsed
			rec.Phase = "ready"
			if stage.TotalDamageHp >= rule.MaxHP {
				stage.IsPassed = true
				rec.Finish()
			}
			r := rsp.(*proto.BossRushLeaveStageRsp)
			r.StageBestScore = stage.BestScore
			r.BestTotalScore = i.BestTotalScore
			r.TotalRankRatio = i.TotalRankRatio
			rec.LastResult = pb.Clone(r).(*proto.BossRushLeaveStageRsp)
			rec.LastResult.Status = 1
			rec.LastDigest = bossDigest(v)
		}
		return nil, nil, 1
	})
	if *status == 1 {
		if r, ok := rsp.(*proto.BossRushQuestRewardRsp); ok {
			r.Rewards = granted
		}
		if len(delta) > 0 {
			g.PackNoticeByItems(s, delta)
		}
	} else {
		// A failed snapshot must not expose uncommitted stage state or score.
		code := *status
		r := rsp.ProtoReflect()
		r.Range(func(f protoreflect.FieldDescriptor, _ protoreflect.Value) bool {
			if f.Number() != 1 && f.Name() != "season_id" {
				r.Clear(f)
			}
			return true
		})
		*status = code
	}
}
// Reconcile a finishing hit only when the same previously recorded monsters have fallen.
func finishedBossCheckpoint(previous, final *proto.BossRushStageBattleInfo) bool {
	if previous == nil || final == nil || previous.StageIndex != final.StageIndex || len(previous.Monsters) == 0 || len(previous.Monsters) != len(final.Monsters) {
		return false
	}
	known := make(map[uint32]bool, len(previous.Monsters))
	wasAlive := false
	for _, m := range previous.Monsters {
		if m.GetMonsterId() == 0 || known[m.MonsterId] {
			return false
		}
		known[m.MonsterId] = true
		wasAlive = wasAlive || m.RemainHp > 0
	}
	for _, m := range final.Monsters {
		if m == nil || !known[m.MonsterId] || m.RemainHp != 0 {
			return false
		}
		delete(known, m.MonsterId)
	}
	return wasAlive
}

func bossDigest(req *proto.BossRushLeaveStageReq) string {
	raw, _ := pb.MarshalOptions{Deterministic: true}.Marshal(req)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
