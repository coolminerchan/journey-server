package gdconf

import (
	"fmt"
	"google.golang.org/protobuf/encoding/protojson"
	"gucooing/lolo/protocol/excel"
	"os"
	"path/filepath"
)

type Quest struct {
	all            *excel.AllQuestDatas
	QuestInfos     map[uint32]*QuestInfo
	Resources      map[uint32]*excel.QuestResourceConfigure
	Chains         map[uint32][]*QuestInfo
	DelegateOffers map[uint32][]DelegateQuestOffer
}

type QuestInfo struct {
	Config            *excel.QuestConfigure
	ConditionSetGroup *excel.ConditionSetGroupConfigure
}

func (g *GameConfig) loadQuest() {
	info := &Quest{
		all:        new(excel.AllQuestDatas),
		QuestInfos: make(map[uint32]*QuestInfo),
		Resources:  make(map[uint32]*excel.QuestResourceConfigure),
		Chains:     make(map[uint32][]*QuestInfo),
	}
	g.Excel.Quest = info
	name := "Quest.json"
	// Honor protobuf JSON aliases such as IsShowQuestStatus1. The generated
	// Go JSON tag contains an underscore and encoding/json silently misses the
	// actual client's alias, which would incorrectly hide every bound entrance.
	raw, err := os.ReadFile(filepath.Join(g.excelPath, name))
	if err != nil {
		panic(err)
	}
	if err = protojson.Unmarshal(raw, info.all); err != nil {
		panic(fmt.Errorf("Quest table: %w", err))
	}
	for _, row := range info.all.GetQuestResource().GetDatas() {
		info.Resources[uint32(row.ID)] = row
	}

	for _, v := range info.all.GetQuest().GetDatas() {
		questInfo := &QuestInfo{
			Config:            v,
			ConditionSetGroup: nil,
		}
		info.QuestInfos[uint32(v.ID)] = questInfo
		// Preserve the explicit table's chain order, never infer ID+1.
		info.Chains[uint32(v.QuestGroup)] = append(info.Chains[uint32(v.QuestGroup)], questInfo)
		for _, v2 := range info.all.GetConditionSetGroup().GetDatas() {
			if v.ConditionSetGroupID == v2.ID {
				questInfo.ConditionSetGroup = v2
				break
			}
		}
	}
	g.loadDelegateQuestOffers(info)
}

func GetQuestChain(group uint32) []*QuestInfo                  { return cc.Excel.Quest.Chains[group] }
func GetQuestResource(id uint32) *excel.QuestResourceConfigure { return cc.Excel.Quest.Resources[id] }

func GetQuestInfos() map[uint32]*QuestInfo {
	if cc == nil || cc.Excel == nil || cc.Excel.Quest == nil {
		return nil
	}
	return cc.Excel.Quest.QuestInfos
}
