package game

import (
	"encoding/json"
	"gucooing/lolo/game/model"
	"strings"
	"testing"
)

func TestPlatformHintOnly(t *testing.T) {
	for input, want := range map[string]string{
		"Android OS 12 / API-32": "Android", "Windows 10 (10.0.0)": "Windows",
		" MICROSOFT WINDOWS 11 ": "Windows", "unknown": "", "": "", "irrelevant Android text": "",
	} {
		if got := journeyPlatform(input); got != want {
			t.Fatalf("hint = %q", got)
		}
	}
	body, err := json.Marshal(&model.Player{JourneyPlatform: "Android"})
	if err != nil || strings.Contains(string(body), "Android") {
		t.Fatal("device hint must not enter saves")
	}
}
