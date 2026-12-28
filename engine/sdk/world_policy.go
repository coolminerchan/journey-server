package sdk

import (
	"github.com/gin-gonic/gin"
	"gucooing/lolo/gdconf"
	"net/http"
)

func clientWorldPolicy(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	capabilities := c.Request.URL.Query()["cap"]
	if len(capabilities) == 1 && capabilities[0] == gdconf.ActivityDisplayCapability {
		if c.Query("scenes") == "2" {
			c.JSON(http.StatusOK, gdconf.WorldSceneCalendar(gdconf.GetActivityCatalog(), gdconf.GetActivityPolicy()))
			return
		}
		c.JSON(http.StatusOK, gdconf.WorldPolicyV6(gdconf.GetActivityCatalog(), gdconf.GetActivityPolicy()))
		return
	}
	if len(capabilities) == 1 && capabilities[0] == gdconf.ActivityCalendarV3Capability && c.GetHeader("Accept") == gdconf.ShopCalendarMediaType {
		versions := c.Request.URL.Query()["shops"]
		if len(versions) == 1 && versions[0] == "5" {
			c.JSON(http.StatusOK, gdconf.WorldShopCalendarV5(gdconf.GetActivityCatalog(), gdconf.GetActivityPolicy()))
			return
		}
		c.JSON(http.StatusOK, gdconf.WorldShopCalendar(gdconf.GetActivityCatalog(), gdconf.GetActivityPolicy()))
		return
	}
	if len(capabilities) == 1 && capabilities[0] == gdconf.ActivityCalendarV3Capability {
		c.JSON(http.StatusOK, gdconf.WorldPolicyV3(gdconf.GetActivityCatalog(), gdconf.GetActivityPolicy()))
		return
	}
	if len(capabilities) == 1 && capabilities[0] == gdconf.ActivityCalendarCapability {
		c.JSON(http.StatusOK, gdconf.WorldPolicyV2(gdconf.GetActivityCatalog(), gdconf.GetActivityPolicy()))
		return
	}
	c.JSON(http.StatusOK, gdconf.WorldPolicy(gdconf.GetActivityCatalog(), gdconf.GetActivityPolicy()))
}
