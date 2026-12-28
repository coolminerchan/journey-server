package gdconf

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"
)

const ActivityDisplayCapability = "activity-display-v6"

// Only the selected public rows and the absolute pass window leave the instance.
// Clients map the IDs to their own bundled templates. No table or file data is accepted.
type ClientDisplayCalendar struct {
	OperatingIDs []uint32 `json:"operating_ids"`
	PhotoID      uint32   `json:"photo_id"`
	PassID       uint32   `json:"pass_id"`
	PassStart    int64    `json:"pass_start"`
	PassEnd      int64    `json:"pass_end"`
	SpringID     uint32   `json:"spring_id,omitempty"`
	HotpotID     uint32   `json:"hotpot_id,omitempty"`
}

type ClientWorldPolicyV6 struct {
	ClientShopCalendarV5
	DisplayCalendar ClientDisplayCalendar `json:"display_calendar"`
}

// Older profiles could select all three restaurants, which share one game screen.
// Keep such saves readable and use a deterministic newest-first preference.
func restaurantChoice(ids []uint32) (choice uint32, count int) {
	for _, candidate := range []uint32{5087, 12001, 12000} {
		for _, id := range ids {
			if id == candidate {
				if choice == 0 {
					choice = candidate
				}
				count++
				break
			}
		}
	}
	return
}

func WorldPolicyV6(c *ActivityCatalog, p *ActivityPolicy) ClientWorldPolicyV6 {
	return sceneCalendarAt(c, p, time.Now(), false)
}

func displayCalendarAt(c *ActivityCatalog, p *ActivityPolicy, now time.Time) ClientWorldPolicyV6 {
	return sceneCalendarAt(c, p, now, true)
}

func WorldSceneCalendar(c *ActivityCatalog, p *ActivityPolicy) ClientWorldPolicyV6 {
	return sceneCalendarAt(c, p, time.Now(), true)
}

func sceneCalendarAt(c *ActivityCatalog, p *ActivityPolicy, now time.Time, extended bool) ClientWorldPolicyV6 {
	if p == nil {
		p = DefaultActivityPolicy()
	}
	out := ClientWorldPolicyV6{ClientShopCalendarV5: WorldShopCalendarV5(c, p)}
	out.Version = 6
	display := &out.DisplayCalendar
	display.OperatingIDs = []uint32{}
	if c != nil {
		chosen, _ := restaurantChoice(p.Activities)
		for _, r := range c.ActiveAt(p, now) {
			switch r.NewActivityType {
			case 4:
				if extended && r.ID == p.SceneActivity && (r.ID == 4004 || r.ID == 5089) && c.SupportedByPolicy(r, p) {
					display.HotpotID = r.ID
				}
				if r.ID == p.SceneActivity && (r.ID == 4001 || r.ID == 5082) && c.SupportedByPolicy(r, p) {
					display.SpringID = r.ID
				}
			case 5:
				if r.ID == 12000 || r.ID == 12001 || r.ID == 5087 {
					if r.ID != chosen {
						continue
					}
				}
				if c.SupportedByPolicy(r, p) {
					display.OperatingIDs = append(display.OperatingIDs, r.ID)
				}
			case 9:
				if (extended || (r.ID != 8000 && r.ID != 8001)) && r.ID == p.SceneActivity && c.SupportedByPolicy(r, p) {
					display.PhotoID = r.ID
				}
			case 3:
				if r.ID == p.BattlePass && c.SupportedByPolicy(r, p) {
					display.PassID = r.ID
					display.PassStart, display.PassEnd = p.PassWindow(r)
				}
			}
		}
	}
	out.Revision = ""
	raw, _ := json.Marshal(out)
	sum := sha256.Sum256(raw)
	out.Revision = hex.EncodeToString(sum[:])
	return out
}
