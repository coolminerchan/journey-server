package game

import (
	"bytes"
	"encoding/json"
	"errors"
	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/upgradematerials"
	"gucooing/lolo/protocol/proto"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Private GUI-only local IPC. No HTTP route, public listener or player request
// can submit an administration command. It is disabled in ordinary launches.
const mailAdminDirEnv = "MIAOMIAO_MAIL_ADMIN_DIR"
const mailAdminSessionEnv = "MIAOMIAO_MAIL_ADMIN_SESSION"

type adminRedemptionDefinition struct {
	Code      string `json:"code"`
	ExpiresAt int64  `json:"expires_at"`
	Quota     uint32 `json:"quota"`
	ItemID    uint32 `json:"item_id"`
	Quantity  int64  `json:"quantity"`
}

type mailAdminRequest struct {
	Event       eventInput                `json:"event,omitempty"`
	Redemption  adminRedemptionDefinition `json:"redemption,omitempty"`
	UID         uint32                    `json:"uid,omitempty"`
	WardrobeSHA string                    `json:"wardrobe_sha256,omitempty"`
	Version     int                       `json:"version"`
	Session     string                    `json:"session"`
	ID          string                    `json:"id"`
	Operation   string                    `json:"operation"`
	BatchID     string                    `json:"batch_id"`
	BatchIDs    []string                  `json:"batch_ids,omitempty"`
	AudienceSHA string                    `json:"audience_sha256"`
	PreviewedAt int64                     `json:"previewed_at_ms"`
	Content     db.BroadcastContent       `json:"content"`
}
type mailAdminResponse struct {
	Version int    `json:"version"`
	Session string `json:"session"`
	ID      string `json:"id"`
	Value   any    `json:"value,omitempty"`
	Error   string `json:"error,omitempty"`
}
type mailResource struct {
	ID   uint32 `json:"id"`
	Name string `json:"name"`
}

var mailResources = []mailResource{{108, "菱石"}, {102, "星石"}, {126, "扭蛋币"}, {109, "喵币"}, {119, "ROTA点数（积分商店用）"}, {104, "招募券（104）"}, {110, "招募券（110）"}, {114, "玩偶服兑换券"}, {134, "周年币"}, {6044, "抽奖券"}, {101, "金币"}}

type adminMailNotice struct{ Rows []*db.OFMail }

func (n *adminMailNotice) UserID() uint32 { return 0 }

type mailAdminBridge struct {
	directory, session string
	stop, done         chan struct{}
	once               sync.Once
	game               *Game
	wardrobeReload     atomic.Bool
	pendingWardrobe    map[uint32]time.Time // game loop only
	wardrobeRetryAt    time.Time
}

func mailAdminTarget(directory, session string) error {
	if !filepath.IsAbs(directory) || !onlineStatusSessionPattern.MatchString(session) || filepath.Base(directory) != session {
		return errors.New("invalid private mail session")
	}
	real, err := filepath.EvalSymlinks(directory)
	if err != nil || !strings.EqualFold(filepath.Clean(real), filepath.Clean(directory)) {
		return errors.New("redirected private mail directory")
	}
	for _, dir := range []string{directory, filepath.Join(directory, "requests"), filepath.Join(directory, "responses")} {
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("private mail directory unavailable")
		}
	}
	return nil
}
func mailAdminFromEnvironment(g *Game) (*mailAdminBridge, error) {
	directory, session := os.Getenv(mailAdminDirEnv), os.Getenv(mailAdminSessionEnv)
	if directory == "" && session == "" {
		return nil, nil
	}
	if err := mailAdminTarget(directory, session); err != nil {
		return nil, err
	}
	b := &mailAdminBridge{directory: directory, session: session, stop: make(chan struct{}), done: make(chan struct{}), game: g}
	go b.loop()
	return b, nil
}
func (b *mailAdminBridge) close() {
	if b != nil {
		b.once.Do(func() { close(b.stop) })
		<-b.done
	}
}
func (b *mailAdminBridge) loop() {
	defer close(b.done)
	timer := time.NewTicker(200 * time.Millisecond)
	defer timer.Stop()
	for {
		select {
		case <-b.stop:
			return
		case <-b.game.doneChan:
			return
		case <-timer.C:
			b.scan()
		}
	}
}
func writeMailAdminResponse(path string, value any) error {
	body, err := json.Marshal(value)
	if err != nil {
		return err
	}
	pending := path + ".tmp"
	f, err := os.OpenFile(pending, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(body)
	if err == nil {
		err = f.Sync()
	}
	closed := f.Close()
	if err == nil {
		err = closed
	}
	if err == nil {
		err = os.Rename(pending, path)
	}
	if err != nil {
		_ = os.Remove(pending)
	}
	return err
}
func (b *mailAdminBridge) scan() {
	entries, err := os.ReadDir(filepath.Join(b.directory, "requests"))
	if err != nil {
		return
	}
	limit := 0
	for _, entry := range entries {
		if limit >= 32 {
			return
		}
		name := entry.Name()
		id := strings.TrimSuffix(name, ".json")
		if name != id+".json" || !onlineStatusSessionPattern.MatchString(id) || entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		output := filepath.Join(b.directory, "responses", name)
		if _, err := os.Lstat(output); err == nil {
			continue
		}
		limit++
		response := mailAdminResponse{Version: 1, Session: b.session, ID: id}
		path := filepath.Join(b.directory, "requests", name)
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() > 65536 {
			response.Error = "邮件请求文件无效"
		} else {
			body, err := os.ReadFile(path)
			var req mailAdminRequest
			decoder := json.NewDecoder(bytes.NewReader(body))
			decoder.DisallowUnknownFields()
			if err != nil || decoder.Decode(&req) != nil || decoder.Decode(&struct{}{}) != io.EOF || req.Version != 1 || req.ID != id || req.Session != b.session {
				response.Error = "邮件请求校验失败"
			} else {
				response.Value, response.Error = b.execute(req, time.Now())
			}
		}
		_ = writeMailAdminResponse(output, response)
	}
}
func (b *mailAdminBridge) execute(req mailAdminRequest, now time.Time) (any, string) {
	if strings.HasPrefix(req.Operation, "events-") {
		return b.hostEventCommand(req.Operation, req.Event)
	}
	if req.Operation == "wardrobe-status" {
		raw, pending, err := db.WardrobeGrantState(req.UID)
		if err != nil {
			return nil, "在当前实例读取此 UID 失败，请核对账号及实例"
		}
		var player model.Player
		if len(raw) != 0 && json.Unmarshal(raw, &player) != nil {
			return nil, "无法读取此账号的衣柜存档"
		}
		plan, err := player.PlanWardrobeGrant(gdconf.GetWardrobeCatalog())
		if err != nil {
			return nil, err.Error()
		}
		return map[string]any{"uid": req.UID, "pending": pending, "owned": plan.Owned, "eligible": plan.Eligible, "restricted": plan.Restricted}, ""
	}
	if req.Operation == "wardrobe-all" {
		if gdconf.GetWardrobeCatalog() == nil {
			return nil, "服饰目录未加载，未提交补领"
		}
		count, err := db.QueueWardrobeGrants()
		if err != nil {
			return nil, err.Error()
		}
		b.wardrobeReload.Store(true)
		return map[string]int{"accounts": count}, ""
	}
	if req.Operation == "redemption-create" {
		if !gdconf.GetGameplayRules().RedemptionCodesEnabled {
			return nil, "请先启用此实例的兑换码功能"
		}
		def := req.Redemption
		if def.ExpiresAt <= now.Unix() || def.ExpiresAt > now.AddDate(1, 0, 0).Unix() {
			return nil, "请选择一年内的有效截止日期"
		}
		allowed := false
		for _, row := range mailResources {
			if row.ID == def.ItemID {
				allowed = true
				break
			}
		}
		if !allowed || gdconf.GetItemConfigure(def.ItemID) == nil {
			return nil, "请选择目录内的奖励"
		}
		rewards := []gdconf.ActivityReward{{ItemID: def.ItemID, ItemNum: def.Quantity}}
		if err := db.CreateRedemptionCode(def.Code, 0, def.ExpiresAt, def.Quota, rewards); err != nil {
			return nil, "创建失败，请检查兑换码、数量和使用名额，或核对已有同名兑换码"
		}
		return map[string]any{"created": true, "quota": def.Quota, "expires_at": def.ExpiresAt}, ""
	}
	if req.Operation == "wardrobe-preview" || req.Operation == "wardrobe-apply" {
		if req.UID == 0 {
			return nil, "请选择玩家 UID"
		}
		user, err := db.GetOFUserBySdkUid(req.UID)
		if err != nil || user == nil {
			return nil, "所选 UID 在此实例不存在"
		}
		result, err := b.game.InvokePlayerFunc(user.UserId, func(p *model.Player) (any, error) {
			return b.game.wardrobeGrant(p, req.Operation == "wardrobe-apply", req.WardrobeSHA)
		}, 5*time.Second)
		if err != nil {
			return nil, err.Error()
		}
		return result, ""
	}
	if req.Operation == "discard-preview" {
		delivered, err := db.DiscardBroadcastPreview(req.BatchID)
		if err != nil {
			return nil, err.Error()
		}
		return map[string]any{"id": req.BatchID, "delivered": delivered}, ""
	}
	if req.Operation == "receipts" {
		outcomes, err := db.BroadcastBatchOutcomes(req.BatchIDs)
		if err != nil {
			return nil, "无法核对邮件发送结果：" + err.Error()
		}
		return outcomes, ""
	}
	if req.Operation == "catalog" {
		rows, err := db.RecentBroadcastMails()
		if err != nil {
			return nil, "无法读取邮件记录：" + err.Error()
		}
		return map[string]any{"ready": true, "resources": mailResources, "upgrade_materials": upgradeMailCatalog(), "history": rows}, ""
	}
	if req.Operation != "preview" && req.Operation != "send" {
		return nil, "不支持的邮件操作"
	}
	if err := db.ValidateBroadcastContent(req.Content); err != nil {
		return nil, err.Error()
	}
	for _, a := range req.Content.Awards {
		item := gdconf.GetItemConfigure(a.ItemID)
		material, isMaterial := upgradematerials.Lookup(a.ItemID)
		ticket := a.ItemID == 6044 && item.GetNewBagItemTag() == 12
		if item == nil || (item.NewBagItemTag != int32(proto.EBagItemTag_EBagItemTag_Currency) && !ticket && (!isMaterial || material.Tag != item.NewBagItemTag)) {
			return nil, "奖励资源配置不可用"
		}
	}
	if req.Operation == "preview" {
		preview, err := db.PreviewBroadcastMail(req.Content)
		if err != nil {
			return nil, "预览失败：" + err.Error()
		}
		return map[string]any{"recipients": preview.Recipients, "audience_sha256": preview.AudienceSHA, "payload_sha256": preview.PayloadSHA, "previewed_at_ms": now.UnixMilli()}, ""
	}
	// Read an existing committed receipt first, including after a response loss
	// or service restart. Only a new send needs a fresh ten-minute preview.
	exists, err := db.BroadcastMailExists(req.BatchID)
	if err != nil {
		return nil, "邮件记录不可用"
	}
	if !exists && (req.PreviewedAt > now.Add(5*time.Second).UnixMilli() || req.PreviewedAt < now.Add(-10*time.Minute).UnixMilli()) {
		return nil, "预览已过期，请重新预览"
	}
	receipt, rows, repeated, err := db.SendBroadcastMail(req.BatchID, req.Content, req.AudienceSHA, now)
	if err != nil {
		return nil, "邮件未发送：" + err.Error()
	}
	if len(rows) > 0 {
		select {
		case b.game.gateTaskChan <- &adminMailNotice{Rows: rows}:
		case <-b.stop:
		case <-b.game.doneChan:
		}
	}
	return map[string]any{"id": receipt.ID, "sent_at": receipt.SentAt, "recipients": receipt.Recipients, "title": receipt.Title, "repeated": repeated, "delivered": true}, ""
}

func upgradeMailCatalog() []mailResource {
	rows := make([]mailResource, 0, len(upgradematerials.All))
	for _, v := range upgradematerials.All {
		rows = append(rows, mailResource{v.ID, v.Name})
	}
	return rows
}
