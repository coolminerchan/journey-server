package sdk

import (
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"gucooing/lolo/config"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/quick"
)

// These read-only endpoints accept POSTs from the game but do not bind their
// form fields. Consume the body before writing a response: on Windows closing
// a connection with unread request bytes can reset a chunked notice response.
func consumeDispatchBody(c *gin.Context) {
	if c.Request.Body == nil {
		return
	}
	body := http.MaxBytesReader(c.Writer, c.Request.Body, 2<<20)
	if _, err := io.Copy(io.Discard, body); err != nil {
		status := http.StatusBadRequest
		var oversized *http.MaxBytesError
		if errors.As(err, &oversized) {
			status = http.StatusRequestEntityTooLarge
		}
		c.AbortWithStatus(status)
	}
}

func getNoticeList(c *gin.Context) {
	c.JSON(http.StatusOK, &quick.GetNoticeList{
		Data:       gdconf.GetNoticeList(),
		ServerTime: time.Now().Unix(),
	})
}

func getNoticeUrlList(c *gin.Context) {
	urls := make([]string, 0)
	c.JSON(http.StatusOK, &quick.GetNoticeList{
		Data:       urls,
		ServerTime: time.Now().Unix(),
	})
}

func getLoginUrlList(c *gin.Context) {
	c.String(http.StatusOK, "")
}

func regionInfo(c *gin.Context) {
	var req quick.RegionInfoRequest
	if err := c.ShouldBind(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Invalid request parameters",
		})
		return
	}

	conf := config.GetGateWay()
	info := &quick.RegionInfo{
		Status:           true,
		Message:          "success",
		GateTcpIp:        conf.GetOuterIp(),
		GateTcpPort:      conf.GetOuterPort(),
		IsServerOpen:     true,
		Text:             "",
		ClientLogTcpIp:   config.GetLogServer().GetOuterIp(),
		ClientLogTcpPort: config.GetLogServer().GetOuterPort(),
		CurrentVersion:   gdconf.GetClientVersion(req.Version),
		PhotoShareCdnUrl: photoURL(c),
	}
	if version, _ := negotiatedRetailContent(c, req.Version, info.CurrentVersion); version != "" {
		info.CurrentVersion = version
	}

	c.JSONP(http.StatusOK, info)
}

func clientHotUpdate(c *gin.Context) {
	// alg.ProxyGin(c, "http://dsp-prod-of.inutan.com:18881/dispatch/client_hot_update")
	var req quick.RegionInfoRequest
	if err := c.ShouldBind(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Invalid request parameters",
		})
		return
	}

	info := &quick.GMClientConfig{
		Status:               true,
		Message:              "success",
		HotOssUrl:            "http://cdn3-of.inutan.com/Resources;https://cdn3-of.inutan.com/Resources",
		CurrentVersion:       gdconf.GetClientVersion(req.Version),
		Server:               "cn_prod_main",
		SsAppId:              "",
		SsServerUrl:          "https://te-of.inutan.com",
		OpenGm:               false,
		OpenErrorLog:         true,
		OpenNetConnectingLog: true,
		IpAddress:            c.ClientIP(),
		PayUrl:               "http://api-callback-of.inutan.com:19701",
		IsTestServer:         true,
		ErrorLogLevel:        0,
		ServerId:             "10001",
		OpenCs:               true,
	}
	if req.Version == "2026-10-21-14-08-39" {
		info.Server = "cn-android"
		info.HotOssUrl = "http://127.0.0.1:18881/Resources;http://127.0.0.1:18881/Resources"
		info.SsServerUrl, info.PayUrl = "", ""
		info.OpenErrorLog, info.OpenNetConnectingLog = false, false
	} else if version, localCDN := negotiatedRetailContent(c, req.Version, info.CurrentVersion); version != "" {
		info.CurrentVersion = version
		info.HotOssUrl = localCDN + ";" + localCDN
	}

	c.JSONP(http.StatusOK, info)
}

func getClientBlackList(c *gin.Context) {
	c.JSON(http.StatusOK, []*quick.ClientBlack{
		{ID: 100, MANUFACTURER: "RETRY_LIMITATION", MODEL: "4"},
		{ID: 600, MANUFACTURER: "HUAWEI", MODEL: ""},
		{ID: 1000, MANUFACTURER: "Samsung", MODEL: ""},
		{ID: 2000, MANUFACTURER: "Sony", MODEL: ""},
	})
}
