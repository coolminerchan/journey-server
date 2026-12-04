package gdconf

import (
	"fmt"
	"google.golang.org/protobuf/encoding/protojson"
	"gucooing/lolo/protocol/excel"
	"os"
	"path/filepath"
)

// Offers come from the actual NPC function 13 -> DelegateQuestPool link.
// An unused Quest row is not an NPC offer, and BeforeID is not ID+1.
type DelegateQuestOffer struct {
	NPC  *excel.InfoConfigure
	Rule *excel.DelegateQuestPoolGroupInfo
}

func (g *GameConfig) loadDelegateQuestOffers(quests *Quest) {
	quests.DelegateOffers = map[uint32][]DelegateQuestOffer{}
	raw, err := os.ReadFile(filepath.Join(g.excelPath, "NPC.json"))
	if os.IsNotExist(err) {
		return
	}
	if err != nil {
		panic(err)
	}
	var table excel.AllNPCDatas
	if err = protojson.Unmarshal(raw, &table); err != nil {
		panic(fmt.Errorf("NPC delegate table: %w", err))
	}
	pools := map[int32]*excel.DelegateQuestPoolConfigure{}
	for _, row := range table.GetDelegateQuestPool().GetDatas() {
		pools[row.ID] = row
	}
	for _, npc := range table.GetInfo().GetDatas() {
		for _, function := range npc.Funcs {
			if function.NewNPCFunction != 13 {
				continue
			}
			pool := pools[function.SubMeterID]
			if pool == nil {
				continue
			}
			for _, row := range pool.DelegateQuestPoolGroupInfo {
				if row == nil || row.QuestID <= 0 {
					continue
				}
				q := quests.QuestInfos[uint32(row.QuestID)]
				if q == nil || q.Config.NewType != 8 {
					continue
				}
				quests.DelegateOffers[uint32(row.QuestID)] = append(quests.DelegateOffers[uint32(row.QuestID)], DelegateQuestOffer{NPC: npc, Rule: row})
			}
		}
	}
}

func GetDelegateQuestOffers(id uint32) []DelegateQuestOffer {
	if cc == nil || cc.Excel == nil || cc.Excel.Quest == nil {
		return nil
	}
	return cc.Excel.Quest.DelegateOffers[id]
}
