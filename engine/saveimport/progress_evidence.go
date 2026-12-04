package saveimport

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/game/model"
	wire "gucooing/lolo/protocol/proto"
	"io"
	"strings"
)

func (a *Archive) readProgressEvidence(members map[string]*zip.File) error {
	f := members["progress-evidence.json"]
	if f == nil {
		return nil
	}
	raw, err := boundedRead(f, 65536)
	if err != nil {
		return err
	}
	var meta struct {
		ManualAbyss *model.ManualAbyssCorrection `json:"manual_abyss_correction,omitempty"`
		Format      string                       `json:"format"`
		UID         uint32                       `json:"uid"`
		PlayerID    uint32                       `json:"player_id"`
		MainSHA     string                       `json:"main_sha256"`
		SourceSHA   string                       `json:"source_archive_sha256"`
		Records     []struct {
			Path    string `json:"path"`
			SHA     string `json:"sha256"`
			Message string `json:"message"`
		} `json:"records"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	parseErr := decoder.Decode(&meta)
	var extra any
	if parseErr != nil || decoder.Decode(&extra) != io.EOF || (meta.Format != "journey.progress-evidence.v1" && meta.Format != "journey.progress-evidence.v2" && meta.Format != "journey.progress-evidence.v3" && meta.Format != "journey.progress-evidence.v4") || meta.UID != a.UID || meta.PlayerID != a.PlayerID || len(meta.SourceSHA) != 64 || len(meta.Records) != len(a.Records) {
		return errors.New("进度补充来源、身份或记录数不一致")
	}
	if meta.Format == "journey.progress-evidence.v1" && meta.ManualAbyss != nil || meta.Format == "journey.progress-evidence.v2" && meta.ManualAbyss == nil {
		return errors.New("人工深渊修正必须使用明确的进度补充 v2 格式")
	}
	if meta.ManualAbyss != nil {
		if e := meta.ManualAbyss.ValidateShape(a.UID); e != nil {
			return e
		}
		a.ManualAbyss = meta.ManualAbyss
	}
	allowed := map[string]bool{"PlayerMainDataRsp": true, "GetAchieveOneGroupRsp": true, "GetAchieveGroupListRsp": true, "PosterIllustrationListRsp": true, "AbyssInfoRsp": true, "GachaListRsp": true, "GachaRecordRsp": true, "GetCollectItemIdsRsp": true}
	if meta.Format == "journey.progress-evidence.v3" {
		var fields map[string]json.RawMessage
		json.Unmarshal(raw, &fields)
		if len(fields) != 6 || meta.ManualAbyss != nil {
			return errors.New("祈愿树专用补充必须是六字段 v3，不能混入人工通关或其它模块")
		}
		allowed = map[string]bool{"PlayerMainDataRsp": true, "BlessTreeNotice": true, "BlessTreeRsp": true}
		for _, record := range a.Records {
			switch m := record.Message.(type) {
			case *wire.BlessTreeNotice:
				if m.Status != 1 {
					return errors.New("祈愿树来源必须是成功响应")
				}
			case *wire.BlessTreeRsp:
				if m.Status != 1 {
					return errors.New("祈愿树来源必须是成功响应")
				}
			}
		}
		a.BlessingTreeOnly = true
	}
	if meta.Format == "journey.progress-evidence.v4" {
		var fields map[string]json.RawMessage
		json.Unmarshal(raw, &fields)
		if len(fields) != 6 || meta.ManualAbyss != nil {
			return errors.New("商店历史专用补充必须是六字段 v4，不能混入其它模块")
		}
		allowed = map[string]bool{"PlayerMainDataRsp": true, "ShopInfoRsp": true, "ShopInitNotice": true}
		for _, record := range a.Records {
			switch m := record.Message.(type) {
			case *wire.ShopInfoRsp:
				if m.Status != 1 || m.ShopId == 0 || len(m.Grids) == 0 {
					return errors.New("商店历史必须包含成功且非空的个人状态")
				}
			case *wire.ShopInitNotice:
				if m.Status != 1 {
					return errors.New("商店初始化来源必须成功")
				}
			}
		}
		a.ShopHistoryOnly = true
	}
	seen := map[string]bool{}
	mainCount := 0
	a.ProgressSourceHashes = map[string]string{}
	byPath := map[string]string{}
	for _, r := range a.Records {
		byPath[r.Source] = string(r.Message.ProtoReflect().Descriptor().Name())
	}
	for _, r := range meta.Records {
		name := strings.TrimPrefix(r.Message, "proto.")
		if seen[r.Path] || !allowed[name] || byPath[r.Path] != name || members[r.Path] == nil {
			return errors.New("进度补充包含未允许或重复的业务响应")
		}
		seen[r.Path] = true
		if name == "PlayerMainDataRsp" {
			mainCount++
		}
		a.ProgressSourceHashes[r.Path] = r.SHA
		body, e := boundedRead(members[r.Path], maxMessage)
		if e != nil {
			return e
		}
		sum := sha256.Sum256(body)
		if hex.EncodeToString(sum[:]) != r.SHA || name == "PlayerMainDataRsp" && r.SHA != meta.MainSHA {
			return errors.New("进度补充原始响应散列不一致")
		}
	}
	if len(seen) < 2 || mainCount != 1 {
		return errors.New("进度补充无响应")
	}
	sum := sha256.Sum256(raw)
	a.ProgressOnly = true
	a.ProgressMarkerSHA = hex.EncodeToString(sum[:])
	return nil
}

func (p *Plan) gameplayCounts() {
	h := p.Player.GameplayProgress
	if h == nil {
		return
	}
	if len(h.DailyTaskArchive) != 0 {
		var task wire.PlayerDailyTask
		if pb.Unmarshal(h.DailyTaskArchive, &task) == nil {
			p.Counts["daily_task_archive_slots"] = len(task.Tasks)
		}
	}
	p.Counts["global_achievement_groups"] = len(h.Groups)
	p.Counts["global_achievement_nonzero"] = 0
	for id, raw := range h.Groups {
		var snapshot wire.GetAchieveOneGroupRsp
		if pb.Unmarshal(raw, &snapshot) != nil || snapshot.Status != 1 || snapshot.CurrentGroupAchieveInfo.GetGroupId() != id {
			p.Counts["global_achievement_diagnostic_unavailable"]++
			continue
		}
		positive := map[uint32]bool{}
		for _, row := range snapshot.CurrentGroupAchieveInfo.AchieveLst {
			if row != nil && row.AchieveId != 0 && row.Count > 0 {
				positive[row.AchieveId] = true
			}
		}
		p.Counts["global_achievement_nonzero"] += len(positive)
	}
	p.Counts["poster_illustrations"] = len(h.PosterStates)
	if len(h.Abyss) > 0 {
		p.Counts["abyss_snapshots"] = 1
	}
	if len(h.GachaList) > 0 {
		p.Counts["gacha_snapshots"] = 1
	}
	p.Counts["gacha_history_snapshots"] = len(h.GachaRecords)
	for _, correction := range h.ManualAbyss {
		p.Counts["manual_abyss_stages"] += len(correction.StageClears)
		if correction.EntryPrerequisite != nil {
			p.Counts["manual_abyss_entry_prerequisites"]++
		}
	}
}
