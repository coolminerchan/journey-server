package gdconf

import (
	_ "embed"
	"encoding/binary"
	"gucooing/lolo/protocol/excel"
	"math"
	"strconv"
	"strings"
)

// Five fixed sampling columns from each channel-verified native palette.
//
//go:embed dye_swatches.bin
var dyeSwatches []byte

func (g *GameConfig) loadDyes() {
	var table excel.AllDyeStuffDatas
	ReadJson(g.excelPath, "DyeStuff.json", &table)
	g.dyes = map[uint32]*excel.DyeDataConfigure{}
	for _, r := range table.GetDyeData().GetDatas() {
		if r != nil && r.ID > 0 {
			g.dyes[uint32(r.ID)] = r
		}
	}
}
func DyeItem(id uint32) *excel.DyeDataConfigure { return cc.dyes[id] }
func DyePrice(key string) (uint32, int64, bool) {
	row := GetGlobalConfigConfigure(key)
	if row == nil || len(row.Values) != 1 {
		return 0, 0, false
	}
	a, b, ok := strings.Cut(row.Values[0], ":")
	if !ok {
		return 0, 0, false
	}
	id, e := strconv.ParseUint(a, 10, 32)
	qty, f := strconv.ParseInt(b, 10, 64)
	return uint32(id), qty, e == nil && f == nil && id > 0 && qty > 0
}
func DyePaletteColor(picture uint32, uv float32, slot int) ([3]uint32, bool) {
	var rgb [3]uint32
	if picture < 1 || picture > 4 || math.IsNaN(float64(uv)) || uv < 0 || uv > 1 || slot < 0 || slot >= 5 {
		return rgb, false
	}
	data := dyeSwatches
	for i := uint32(1); i <= picture; i++ {
		if len(data) < 2 {
			return rgb, false
		}
		h := int(binary.LittleEndian.Uint16(data))
		data = data[2:]
		if h == 0 || len(data) < h*15 {
			return rgb, false
		}
		if i == picture {
			y := min(h-1, int(float32(h)*(uv-float32(math.Floor(float64(uv))))))
			p := data[y*15+3*slot:]
			exp := float32(float32(-1.3)*uv) + 1.5
			for ch := range rgb {
				rgb[ch] = uint32(math.RoundToEven(float64(float32(math.Pow(float64(float32(p[ch])/255), float64(exp)))) * 255))
			}
			return rgb, true
		}
		data = data[h*15:]
	}
	return rgb, false
}
