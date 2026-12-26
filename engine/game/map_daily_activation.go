package game

import (
	"slices"
	"time"

	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/protocol/proto"
)

// Called on the game loop, before any day-dependent response is constructed.
// notify includes inactive rows as well as selected rows so an earlier cached
// tracking row cannot survive a day boundary as an extra third/fourth event.
func (g *Game) ensureMapDailyActivation(s *model.Player, scene uint32, now time.Time, notify bool) proto.StatusCode {
	if !s.MapDailyActivationNeeded(scene, now) {
		return 1
	}
	currentScene := g.worldHistoryScene(s)
	beforeAt := now
	if s.MapDailies != nil {
		key := s.MapDailies.ActiveDay
		if key == "" {
			for existing := range s.MapDailies.Days {
				if existing <= model.MapDailyDayKey(now) && existing > key {
					key = existing
				}
			}
		}
		if old, err := time.ParseInLocation("2006-01-02", key, time.FixedZone("Asia/Shanghai", 8*3600)); err == nil {
			beforeAt = old.Add(12 * time.Hour)
		}
	}
	beforeFlags := s.AvailableFlagIDsAt(currentScene, beforeAt)
	changed := false
	_, _, status := s.QuestRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		var code proto.StatusCode
		changed, code = p.ActivateMapDailiesAt(scene, now)
		return nil, nil, code
	})
	if status != 1 {
		log.Game.Warnf("map daily activation not committed: date=%s scene=%d status=%d", model.MapDailyDayKey(now), scene, status)
		return status
	}
	if changed && notify {
		afterFlags := s.AvailableFlagIDsAt(currentScene, now)
		g.getWordInfo().getScenePlayer(s).replaceSceneFlags(currentScene, afterFlags)
		dailyFlag := map[uint32]bool{}
		for _, def := range gdconf.GetMapDailyDefinitions() {
			if def.SceneID == currentScene {
				dailyFlag[def.FlagID] = true
			}
		}
		var remove, add []uint32
		for _, id := range beforeFlags {
			if dailyFlag[id] && !slices.Contains(afterFlags, id) {
				remove = append(remove, id)
			}
		}
		for _, id := range afterFlags {
			if dailyFlag[id] && !slices.Contains(beforeFlags, id) {
				add = append(add, id)
			}
		}
		if len(remove) != 0 {
			g.send(s, 0, &proto.FlagUnLockRemoveNotice{Status: 1, FlagIds: remove})
		}
		n := &proto.QuestNotice{Status: 1}
		for _, q := range s.GetQuestDetailAt(now).Quests {
			if q != nil && q.ActivityId == 0 {
				if _, known := gdconf.GetMapDailyDefinitions()[q.QuestId]; known {
					n.Quests = append(n.Quests, q)
				}
			}
		}
		if len(n.Quests) != 0 {
			g.send(s, 0, n)
		}
		if len(add) != 0 {
			g.send(s, 0, &proto.FlagUnlockAddNotice{Status: 1, FlagIds: add})
		}
	}
	return 1
}
