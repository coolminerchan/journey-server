package sdk

import (
	"github.com/gin-gonic/gin"
	"gucooing/lolo/db"
	"gucooing/lolo/gdconf"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

func photoURL(c *gin.Context) string {
	if !gdconf.GetGameplayRules().PhotoShareEnabled {
		return ""
	}
	scheme := "http"
	if c.Request.TLS != nil || c.GetHeader("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return (&url.URL{Scheme: scheme, Host: c.Request.Host, Path: "/private-game/photos"}).String()
}
func photoMedia(c *gin.Context) {
	raw := strings.TrimPrefix(c.Param("path"), "/")
	raw = strings.TrimPrefix(raw, "thumb/")
	code, e := strconv.ParseInt(raw, 10, 64)
	if e != nil || code <= 0 || strconv.FormatInt(code, 10) != raw || !gdconf.GetGameplayRules().PhotoShareEnabled {
		c.Status(http.StatusNotFound)
		return
	}
	file, e := db.GetPhotoFile(code)
	if e != nil {
		c.Status(http.StatusNotFound)
		return
	}
	c.Header("Cache-Control", "private, no-cache")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Length", strconv.Itoa(len(file)))
	if c.Request.Method == http.MethodHead {
		c.Header("Content-Type", "image/webp")
		c.Status(200)
		return
	}
	c.Data(200, "image/webp", file)
}
