package saveimport

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	pb "google.golang.org/protobuf/proto"
	wire "gucooing/lolo/protocol/proto"
	"regexp"
	"sort"
)

type lifeHistoryRecord struct {
	Source   string
	Response *wire.GetOneTypeLifePictorialBookCountRsp
}
type packetContext struct {
	Source      string           `json:"source"`
	Message     string           `json:"message"`
	Code        uint32           `json:"msg_id"`
	Stream      uint32           `json:"stream_id"`
	Connection  string           `json:"connection_id"`
	Direction   string           `json:"direction"`
	Packet      uint32           `json:"packet_id"`
	Digest      string           `json:"body_sha256"`
	Fields      map[string]int32 `json:"request_fields"`
	Incomplete  *bool            `json:"connection_incomplete"`
	DecodeError *bool            `json:"decode_error"`
}

// A 1366 response has no profession field. Restore it only with a unique,
// digest-checked request on the same complete connection and PacketId.
func (a *Archive) readLifeHistory(members map[string]*zip.File) error {
	f := members["packet-context.json"]
	if f == nil {
		f = members["export/packet-context.json"]
	}
	if f == nil {
		return nil
	}
	raw, err := boundedRead(f, 16<<20)
	if err != nil {
		return err
	}
	var doc struct {
		Schema  int             `json:"schema_version"`
		Kind    string          `json:"kind"`
		Scope   string          `json:"capture_scope"`
		Records []packetContext `json:"records"`
	}
	if json.Unmarshal(raw, &doc) != nil || doc.Schema != 1 || doc.Kind != "packet_context" || !regexp.MustCompile(`^[a-f0-9]{32}$`).MatchString(doc.Scope) || len(doc.Records) > 20000 {
		return errors.New("图鉴请求上下文格式无效")
	}
	incomplete := map[string]bool{}
	for _, r := range doc.Records {
		if r.Incomplete != nil && *r.Incomplete {
			incomplete[r.Connection] = true
		}
	}
	groups := map[string][]packetContext{}
	sources := map[string]bool{}
	valid := map[string]bool{}
	for _, r := range doc.Records {
		if r.Message != "GetOneTypeLifePictorialBookCountReq" && r.Message != "GetOneTypeLifePictorialBookCountRsp" {
			continue
		}
		request := r.Message == "GetOneTypeLifePictorialBookCountReq"
		direction := "s2c"
		code := uint32(1366)
		if request {
			direction = "c2s"
			code = 1365
		}
		pattern := fmt.Sprintf(`^raw/[0-9]+_s%d_%s_%d_%s\.bin$`, r.Stream, direction, code, r.Message)
		if r.Direction != direction || r.Code != code || r.Connection != fmt.Sprintf("%s:s%d", doc.Scope, r.Stream) || !regexp.MustCompile(pattern).MatchString(r.Source) || sources[r.Source] {
			return errors.New("图鉴请求上下文来源不一致")
		}
		sources[r.Source] = true
		key := fmt.Sprintf("%s:%d", r.Connection, r.Packet)
		groups[key] = append(groups[key], r)
		if r.Incomplete == nil || r.DecodeError == nil || *r.DecodeError || incomplete[r.Connection] || r.Packet == 0 {
			continue
		}
		body := members[r.Source]
		if body == nil {
			body = members["export/"+r.Source]
		}
		if body == nil {
			return errors.New("图鉴上下文引用的原始回包不存在")
		}
		data, e := boundedRead(body, maxMessage)
		if e != nil {
			return e
		}
		sum := sha256.Sum256(data)
		if r.Digest != hex.EncodeToString(sum[:]) {
			return errors.New("图鉴上下文内容校验失败")
		}
		if request {
			req := &wire.GetOneTypeLifePictorialBookCountReq{}
			if pb.Unmarshal(data, req) != nil || len(r.Fields) != 1 || r.Fields["life_type"] != int32(req.LifeType) || req.LifeType < 1 || req.LifeType > 6 {
				return errors.New("图鉴请求职业归属不一致")
			}
		} else if r.Fields != nil {
			return errors.New("图鉴响应不能包含推测职业")
		}
		valid[r.Source] = true
	}
	pairs := [][]packetContext{}
	for _, rows := range groups {
		if len(rows) == 2 && valid[rows[0].Source] && valid[rows[1].Source] && rows[0].Direction != rows[1].Direction {
			if rows[0].Direction == "s2c" {
				rows[0], rows[1] = rows[1], rows[0]
			}
			pairs = append(pairs, rows)
		}
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i][1].Source < pairs[j][1].Source })
	a.LifeHistory = map[uint32]lifeHistoryRecord{}
	for _, pair := range pairs {
		source := pair[1].Source
		file := members[source]
		if file == nil {
			file = members["export/"+source]
		}
		data, _ := boundedRead(file, maxMessage)
		rsp := &wire.GetOneTypeLifePictorialBookCountRsp{}
		if pb.Unmarshal(data, rsp) != nil {
			return errors.New("图鉴次数回包无法解码")
		}
		if rsp.Status != 1 {
			continue
		}
		if len(rsp.LifeAchieveCountLst) > 10000 {
			return errors.New("图鉴次数条数超过上限")
		}
		seen := map[uint32]bool{}
		for _, count := range rsp.LifeAchieveCountLst {
			if count.Id == 0 || seen[count.Id] {
				return errors.New("图鉴次数包含无效或重复物品")
			}
			seen[count.Id] = true
		}
		a.LifeHistory[uint32(pair[0].Fields["life_type"])] = lifeHistoryRecord{Source: source, Response: rsp}
	}
	if len(a.LifeHistory) == 0 {
		a.Warnings = append(a.Warnings, "图鉴次数没有可唯一配对的成功请求，保留为未知")
	}
	return nil
}
