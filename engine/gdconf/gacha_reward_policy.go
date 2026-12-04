package gdconf

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

type PosterGachaRule struct {
	Enabled   bool   `json:"enabled"`
	SSR       int32  `json:"ssr_permyriad"`
	SR        int32  `json:"sr_permyriad"`
	Guarantee int32  `json:"ssr_guarantee"`
	Source    string `json:"source"`
}
type GachaRewardPolicy struct {
	Version int32           `json:"version"`
	Poster  PosterGachaRule `json:"standalone_poster"`
}

func (g *GameConfig) loadGachaRewardPolicy() {
	raw, e := os.ReadFile(filepath.Join(g.configPath, "GachaRewardPolicy.json"))
	if e != nil {
		if os.IsNotExist(e) {
			return
		}
		panic(e)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var p GachaRewardPolicy
	if e = decoder.Decode(&p); e != nil {
		panic(e)
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF || p.Version != 1 || p.Poster.SSR < 0 || p.Poster.SR < 0 || p.Poster.SSR+p.Poster.SR != 10000 || p.Poster.Guarantee < 1 || p.Poster.Guarantee > 1000 || p.Poster.Source != "user-authorized/local" {
		panic(fmt.Errorf("invalid gacha reward policy"))
	}
	g.GachaRewards = &p
}
func GetGachaRewardPolicy() *GachaRewardPolicy {
	if cc == nil {
		return nil
	}
	return cc.GachaRewards
}
