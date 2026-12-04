package gdconf

import (
	_ "embed"
	"encoding/json"
)

//go:embed ReturningRetailRows.json
var returningRetailJSON []byte

// These are exact original tuples. The baseline loader verifies Shop.json against
// its canonical digest before making the extra calendar available.
var returningRetail = func() map[[2]uint32][5]uint32 {
	var rows [][5]uint32
	if err := json.Unmarshal(returningRetailJSON, &rows); err != nil {
		panic(err)
	}
	result := make(map[[2]uint32][5]uint32, len(rows))
	for _, k := range rows {
		grid := [2]uint32{k[0], k[1]}
		if _, ok := result[grid]; ok {
			panic("duplicate returning retail grid")
		}
		result[grid] = k
	}
	return result
}()

func ReturningRetailRow(shop, grid uint32) ([5]uint32, bool) {
	if cc == nil || cc.historicalShops == nil {
		return [5]uint32{}, false
	}
	k, ok := returningRetail[[2]uint32{shop, grid}]
	if !ok {
		return k, false
	}
	h := GetShopInfo(shop)
	if h == nil || h.NewShopType != 0 {
		return k, false
	}
	slot := GetGrid(shop, grid)
	row := GetPools(k[2])[k[3]]
	return k, slot != nil && slot.ShopPoolID == int32(k[2]) && row != nil && row.ItemID == int32(k[4]) && row.ItemNum > 0
}

func ReturningRetailOffer(shop, grid, pool, index, item uint32) bool {
	k, ok := ReturningRetailRow(shop, grid)
	return ok && k == [5]uint32{shop, grid, pool, index, item}
}

// A few discontinued grids reused the very same pool object. The client calendar
// applies to that object, so enumerate only the single selected representative.
var returningRetailPools = func() map[[2]uint32]uint32 {
	out := map[[2]uint32]uint32{}
	for _, key := range returningRetail {
		out[[2]uint32{key[0], key[2]}] = key[1]
	}
	return out
}()

func IsOtherReturningRetailGrid(shop, grid uint32) bool {
	if cc == nil || cc.historicalShops == nil {
		return false
	}
	slot := GetGrid(shop, grid)
	if slot == nil {
		return false
	}
	rep, ok := returningRetailPools[[2]uint32{shop, uint32(slot.ShopPoolID)}]
	return ok && rep != grid
}
