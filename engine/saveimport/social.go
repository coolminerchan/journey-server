package saveimport

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"

	pb "google.golang.org/protobuf/proto"
	wire "gucooing/lolo/protocol/proto"
)

type socialListRecord struct {
	Source   string
	Response *wire.FriendRsp
}

// FriendRsp has no list type. Only a digest-checked request/response pair
// from one complete connection establishes friends, requests or blacklist.
func (a *Archive) readSocialLists(members map[string]*zip.File) error {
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
		return errors.New("好友请求上下文格式无效")
	}
	incomplete := map[string]bool{}
	for _, r := range doc.Records {
		if r.Incomplete != nil && *r.Incomplete {
			incomplete[r.Connection] = true
		}
	}
	groups := map[string][]packetContext{}
	seen, valid := map[string]bool{}, map[string]bool{}
	for _, r := range doc.Records {
		if r.Message != "FriendReq" && r.Message != "FriendRsp" {
			continue
		}
		request := r.Message == "FriendReq"
		direction, code := "s2c", uint32(1740)
		if request {
			direction, code = "c2s", 1739
		}
		pattern := fmt.Sprintf(`^raw/[0-9]+_s%d_%s_%d_%s\.bin$`, r.Stream, direction, code, r.Message)
		if r.Direction != direction || r.Code != code || r.Connection != fmt.Sprintf("%s:s%d", doc.Scope, r.Stream) || !regexp.MustCompile(pattern).MatchString(r.Source) || seen[r.Source] {
			return errors.New("好友请求上下文来源不一致")
		}
		seen[r.Source] = true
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
			return errors.New("好友上下文引用的原始回包不存在")
		}
		data, e := boundedRead(body, maxMessage)
		if e != nil {
			return e
		}
		sum := sha256.Sum256(data)
		if r.Digest != hex.EncodeToString(sum[:]) {
			return errors.New("好友上下文内容校验失败")
		}
		if request {
			req := &wire.FriendReq{}
			if pb.Unmarshal(data, req) != nil || len(r.Fields) != 1 || r.Fields["type"] != int32(req.Type) || req.Type < 0 || req.Type > 3 {
				return errors.New("好友列表分类与请求不一致")
			}
		} else if r.Fields != nil {
			return errors.New("好友响应不能包含推测分类")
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
	a.SocialLists = map[uint32]socialListRecord{}
	for _, pair := range pairs {
		source := pair[1].Source
		f := members[source]
		if f == nil {
			f = members["export/"+source]
		}
		data, e := boundedRead(f, maxMessage)
		if e != nil {
			return e
		}
		rsp := &wire.FriendRsp{}
		if pb.Unmarshal(data, rsp) != nil {
			return errors.New("好友回包无法解码")
		}
		if rsp.Status != 1 {
			continue
		}
		if len(rsp.Info) > 5000 {
			return errors.New("好友列表条数超过上限")
		}
		seenUID := map[uint32]bool{}
		for _, row := range rsp.Info {
			if row == nil || row.Info == nil || row.Info.PlayerId == 0 || row.Info.PlayerLabel == 0 || seenUID[row.Info.PlayerLabel] {
				return errors.New("好友列表含无效或重复身份")
			}
			seenUID[row.Info.PlayerLabel] = true
		}
		a.SocialLists[uint32(pair[0].Fields["type"])] = socialListRecord{Source: source, Response: rsp}
	}
	return nil
}
