package sdk

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"gucooing/lolo/gdconf"
)

type retailClientBuild struct{ program, base, content string }

var retailBuilds = []retailClientBuild{
	{"2026-10-21-14-05-50", "2026-11-25-19-54-41", "2026-12-02-20-00-41"},
	{"2026-10-21-14-06-13", "2026-11-25-19-54-31", "2026-12-02-20-00-31"},
}

func retailBuildFor(program, configured string) (retailClientBuild, bool) {
	for _, b := range retailBuilds {
		if program == b.program && configured == program+"_"+b.base {
			return b, true
		}
	}
	return retailClientBuild{}, false
}

func supportedRetailBuild(program, configured string) (retailClientBuild, bool) {
	// The shared retail catalog is loaded as one unit after validation of the
	// original Shop.json. Do not advertise it for an older data directory.
	if !gdconf.IsFurnitureRetailGrid(18000, 6040001) {
		return retailClientBuild{}, false
	}
	return retailBuildFor(program, configured)
}

func retailContentInfo(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	program := c.Query("program")
	b, found := supportedRetailBuild(program, gdconf.GetClientVersion(program))
	if !found || c.Query("base") != b.base {
		c.JSON(http.StatusOK, gin.H{"version": ""})
		return
	}
	c.JSON(http.StatusOK, gin.H{"version": b.content})
}

// The updated launcher supplies its own loopback content listener only after
// validating the base and installing the two derived files. Stock clients
// keep their configured game version and standard asset origin.
func negotiatedRetailContent(c *gin.Context, program, configured string) (string, string) {
	b, found := supportedRetailBuild(program, configured)
	if !found || c.GetHeader("X-Journey-Shop-Version") != b.content {
		return "", ""
	}
	raw := c.GetHeader("X-Journey-Shop-Port")
	port, err := strconv.ParseUint(raw, 10, 16)
	if err != nil || port == 0 || strconv.FormatUint(port, 10) != raw {
		return "", ""
	}
	c.Header("Cache-Control", "no-store")
	return b.program + "_" + b.content, "http://127.0.0.1:" + raw + "/Resources"
}
