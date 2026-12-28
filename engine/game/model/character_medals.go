package model

import "gucooing/lolo/protocol/proto"

func (s *Player) RestoreCharacterMedals(r *proto.GetCharacterAchievementListRsp) {
	if r.GetStatus() != 1 || r.GetCharacterId() == 0 || s.Character == nil {
		return
	}
	c := s.Character.CharacterMap[r.CharacterId]
	if c == nil {
		return
	}
	a := c.GetCharacterAchievement()
	if a.Observed == nil {
		a.Observed = map[uint32]uint64{}
	}
	for _, event := range r.CharacterAchievementLst {
		if event.GetAchieveId() != 0 {
			a.Observed[event.AchieveId] = max(a.Observed[event.AchieveId], event.Count)
		}
	}
	a.HasRewardedIds = unionIDs(a.HasRewardedIds, r.RewardedIdLst)
	a.RewardedIndexLst = unionIDs(a.RewardedIndexLst, r.HasRewardedIds)
	c.IsUnlockPayment = c.IsUnlockPayment || r.IsUnlockedPayment
}

// Count a confirmed battle once for each participating character. The first
// squad position is the captain. Historical counts from imports can be higher.
func (s *Player) RecordPartyVictory() {
	if s.Team == nil || s.Team.TeamInfo == nil || s.Character == nil {
		return
	}
	s.recordTeamVictory(s.Team.TeamInfo)
}

func (s *Player) recordTeamVictory(team *TeamInfo) {
	if team == nil || s.Character == nil {
		return
	}
	seen := map[uint32]bool{}
	for pos, id := range []uint32{team.Char1, team.Char2, team.Char3} {
		if seen[id] || id == 0 {
			continue
		}
		seen[id] = true
		c := s.Character.CharacterMap[id]
		if c == nil {
			continue
		}
		s.RecordActivityEvent(int32(proto.EAchieveCondition_EAchieveCondition_CharacterVictory), id, 1)
		a := c.GetCharacterAchievement()
		if a.PartyVictories < ^uint64(0) {
			a.PartyVictories++
		}
		if pos == 0 && a.CaptainVictories < ^uint64(0) {
			a.CaptainVictories++
		}
	}
}
