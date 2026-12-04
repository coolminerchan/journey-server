package gdconf

import (
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/protocol/excel"
)

type Fashion struct {
	Catalog       *WardrobeCatalog
	all           *excel.AllFashionDatas
	FashionAllMap map[uint32]*FashionAllInfo
}

type FashionAllInfo struct {
	FashionId   uint32
	FashionInfo *excel.FashionInfoConfigure
}

func (g *GameConfig) loadFashion() {
	info := &Fashion{
		all:           new(excel.AllFashionDatas),
		FashionAllMap: make(map[uint32]*FashionAllInfo),
	}
	g.Excel.Fashion = info
	var err error
	info.Catalog, err = ReadWardrobeCatalog(g.baseResPath)
	if err != nil {
		log.Game.Warnf("服饰补领目录不可用: %v", err)
	}
	name := "Fashion.json"
	ReadJson(g.excelPath, name, &info.all)

	getFashionAllInfo := func(id int32) *FashionAllInfo {
		if info.FashionAllMap[uint32(id)] == nil {
			info.FashionAllMap[uint32(id)] = &FashionAllInfo{
				FashionId: uint32(id),
			}
		}
		return info.FashionAllMap[uint32(id)]
	}

	for _, v := range info.all.GetFashionInfo().GetDatas() {
		if v.ID != v.ItemID {
			continue
		}
		getFashionAllInfo(v.ID).FashionInfo = v
	}
}

func GetFashionAllInfo(id uint32) *FashionAllInfo {
	return cc.Excel.Fashion.FashionAllMap[id]
}

func GetFashionAllMap() map[uint32]*FashionAllInfo {
	return cc.Excel.Fashion.FashionAllMap
}
