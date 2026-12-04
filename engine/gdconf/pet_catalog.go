package gdconf

import (
	"fmt"
	"gucooing/lolo/protocol/proto"
)

type PetSpecies struct {
	ID              uint32
	DecisionCapture bool
	ReleaseReward   []uint32
}

type PetReleaseOption struct {
	ReleaseRewardID    uint32
	ReleaseRewardCount int64
}

type PetCatalog struct {
	Species  map[uint32]PetSpecies
	ToolCost map[uint32]int64
	Release  map[uint32][]PetReleaseOption
}

func (g *GameConfig) loadPetCatalog() error {
	species, err := readActivityRows[PetSpecies](g.excelPath, "Pet", "Pet")
	if err != nil {
		return err
	}
	tools, err := readActivityRows[struct {
		NeedItemID    uint32
		NeedItemCount int64
	}](g.excelPath, "Expression", "Catcher")
	if err != nil {
		return err
	}
	rewards, err := readActivityRows[struct {
		ID                uint32
		ReleaseRewardItem []PetReleaseOption
	}](g.excelPath, "Pet", "ReleaseReward")
	if err != nil {
		return err
	}
	c := &PetCatalog{Species: indexActivityRows(species, func(v PetSpecies) uint32 { return v.ID }), ToolCost: map[uint32]int64{}, Release: map[uint32][]PetReleaseOption{}}
	for _, r := range tools {
		if r.NeedItemID == 0 || r.NeedItemCount < 1 || c.ToolCost[r.NeedItemID] != 0 {
			return fmt.Errorf("invalid catcher %d", r.NeedItemID)
		}
		c.ToolCost[r.NeedItemID] = r.NeedItemCount
	}
	for _, r := range rewards {
		for _, option := range r.ReleaseRewardItem {
			if option.ReleaseRewardID == 0 || option.ReleaseRewardCount <= 0 || option.ReleaseRewardCount > 1000 {
				return fmt.Errorf("invalid pet release group %d", r.ID)
			}
		}
		c.Release[r.ID] = r.ReleaseRewardItem
	}
	for _, s := range species {
		for _, group := range s.ReleaseReward {
			if group != 0 && len(c.Release[group]) == 0 {
				return fmt.Errorf("pet %d has unknown release group %d", s.ID, group)
			}
		}
	}
	g.Pets = c
	return nil
}

func GetPetCatalog() *PetCatalog {
	if cc == nil {
		return nil
	}
	return cc.Pets
}
func IsWorldScene(id uint32) bool {
	return cc != nil && cc.SceneTypes[id] == int32(proto.ESceneType_ESceneType_WorldScene)
}
