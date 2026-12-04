package gdconf

import (
	"fmt"
	"time"
)

type KoiDefinition struct {
	ID, Params1, Params2, Params3, Params4 uint32
	SettleTime                             string
}

func (c *ActivityCatalog) currentKoi(p *ActivityPolicy) (ActivityDefinition, KoiDefinition, bool) {
	row, ok := c.Instances[p.SceneActivity]
	cfg, found := c.Koi[row.Template()]
	return row, cfg, ok && found && row.NewActivityType == 13
}
func KoiCurrent() (ActivityDefinition, KoiDefinition, bool) {
	c := GetActivityCatalog()
	if c == nil || !GetGameplayRules().KoiEnabled {
		return ActivityDefinition{}, KoiDefinition{}, false
	}
	return c.currentKoi(GetActivityPolicy())
}
func (c KoiDefinition) Intervals(row ActivityDefinition) (int64, int64, error) {
	loc := time.FixedZone("CST", 8*3600)
	start, a := time.ParseInLocation(time.DateTime, row.OpeningTime, loc)
	draw, b := time.ParseInLocation(time.DateTime, c.SettleTime, loc)
	end, d := time.ParseInLocation(time.DateTime, row.ClosingTime, loc)
	if a != nil || b != nil || d != nil || draw.Before(start) || end.Before(draw) || c.Params1 == 0 || c.Params2 == 0 || c.Params3 == 0 || c.Params4 == 0 {
		return 0, 0, fmt.Errorf("invalid koi season")
	}
	return draw.Unix() - start.Unix(), end.Unix() - start.Unix(), nil
}
