// Package saveimport restores recorded evidence into this core's typed save model.
package saveimport

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"gucooing/lolo/game/model"
	"io"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"

	pb "google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	wire "gucooing/lolo/protocol/proto"
)

const maxMessage = 16 << 20
const maxArchive = 256 << 20

var packetName = regexp.MustCompile(`_(?:s2c|d0to1|d1to0)_\d+_([A-Za-z0-9_]+)\.bin$`)

type Record struct {
	Source  string
	Message pb.Message
}
type Archive struct {
	ManualAbyss          *model.ManualAbyssCorrection
	ProgressSourceHashes map[string]string
	ProgressOnly         bool
	BlessingTreeOnly     bool
	ShopHistoryOnly      bool
	ProgressMarkerSHA    string
	WorldLevelManual     *model.WorldLevelCorrection
	WorldLevelMarkerSHA  string
	WorldLevelOnly       bool
	decodedBytes         uint64
	Path, Digest         string
	UID, PlayerID        uint32
	Main                 *wire.PlayerMainDataRsp
	Records              []Record
	Scenes               []SceneRecord
	Warnings             []string
	LifeHistory          map[uint32]lifeHistoryRecord
	SocialLists          map[uint32]socialListRecord
}
type SceneRecord struct {
	Source string
	Scene  *wire.SceneData
}

func boundedRead(f *zip.File, limit uint64) ([]byte, error) {
	if f.UncompressedSize64 > limit {
		return nil, errors.New("备份中的文件超过处理上限")
	}
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	b, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if err != nil {
		return nil, err
	}
	if uint64(len(b)) > limit {
		return nil, errors.New("备份中的文件超过处理上限")
	}
	return b, nil
}

func ReadArchive(filename string) (*Archive, error) {
	file, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !stat.Mode().IsRegular() || stat.Size() > maxArchive {
		return nil, errors.New("账号备份大小或类型无效")
	}
	content, err := io.ReadAll(io.LimitReader(file, maxArchive+1))
	if err != nil {
		return nil, err
	}
	if len(content) > maxArchive {
		return nil, errors.New("账号备份超过处理上限")
	}
	h := sha256.New()
	_, _ = h.Write(content)
	z, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return nil, errors.New("请选择有效的账号 ZIP")
	}
	if len(z.File) > 20000 {
		return nil, errors.New("账号备份文件数过多")
	}
	a := &Archive{Path: filename, Digest: hex.EncodeToString(h.Sum(nil))}
	members := map[string]*zip.File{}
	var budget uint64
	for _, f := range z.File {
		n := f.Name
		if len(n) > 512 {
			return nil, errors.New("备份路径长度超过上限")
		}
		if strings.HasPrefix(n, "/") || strings.Contains(n, "\\") || strings.Contains(n, ":") || path.Clean(n) != strings.TrimSuffix(n, "/") || strings.Contains(n, "\x00") || f.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("备份包含无效路径")
		}
		if _, exists := members[n]; exists {
			return nil, errors.New("备份包含重复文件")
		}
		members[n] = f
		if f.UncompressedSize64 > 1<<30 || budget > (1<<30)-f.UncompressedSize64 {
			return nil, errors.New("备份解压总量超过上限")
		}
		budget += f.UncompressedSize64
		if !f.FileInfo().IsDir() {
			reader, err := f.Open()
			if err != nil {
				return nil, err
			}
			n, err := io.Copy(io.Discard, io.LimitReader(reader, int64(f.UncompressedSize64)+1))
			reader.Close()
			if err != nil || uint64(n) != f.UncompressedSize64 {
				return nil, errors.New("账号 ZIP 完整性检查失败")
			}
		}
	}
	files := append([]*zip.File(nil), z.File...)
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	var decoded uint64
	for _, f := range files {
		if path.Dir(f.Name) != "raw" && path.Dir(f.Name) != "export/raw" {
			continue
		}
		match := packetName.FindStringSubmatch(f.Name)
		if match == nil {
			continue
		}
		if len(match[1]) > 128 {
			return nil, errors.New("原始协议名称过长")
		}
		// Only response/notice messages with known generated protocol definitions.
		mt, err := protoregistry.GlobalTypes.FindMessageByName(((&wire.PlayerMainDataRsp{}).ProtoReflect().Descriptor().ParentFile().Package()) + "." + protoreflectName(match[1]))
		if err != nil {
			if len(a.Warnings) < 16 {
				a.Warnings = append(a.Warnings, "未知原始响应保留："+match[1])
			}
			continue
		}
		b, err := boundedRead(f, maxMessage)
		if err != nil {
			return nil, err
		}
		decoded += uint64(len(b))
		if decoded > maxArchive {
			return nil, errors.New("原始响应总量超过上限")
		}
		m := mt.New().Interface()
		if err = pb.Unmarshal(b, m); err != nil {
			return nil, fmt.Errorf("原始协议无法解码：%s", path.Base(f.Name))
		}
		status := m.ProtoReflect().Descriptor().Fields().ByName("status")
		if status != nil && status.Kind() == protoreflect.EnumKind && status.Enum().Name() == "StatusCode" {
			value := m.ProtoReflect().Get(status).Enum()
			if value != 0 && value != 1 {
				continue
			}
		}
		a.Records = append(a.Records, Record{f.Name, m})
		if main, ok := m.(*wire.PlayerMainDataRsp); ok {
			if len(main.PlayerName) > 256 {
				return nil, errors.New("账号昵称长度无效")
			}
			if main.Status != wire.StatusCode_StatusCode_Ok {
				continue
			}
			if main.PlayerId == 0 || main.PlayerLabel == 0 {
				return nil, errors.New("原始主响应缺少登录 UID 或内部角色 ID")
			}
			if a.Main != nil && (a.UID != main.PlayerLabel || a.PlayerID != main.PlayerId) {
				return nil, errors.New("备份包含多个账号或冲突身份，不能合并导入")
			}
			a.Main = main
			a.UID = main.PlayerLabel
			a.PlayerID = main.PlayerId
		}
		if notice, ok := m.(*wire.SceneDataNotice); ok && notice.Data != nil {
			a.Scenes = append(a.Scenes, SceneRecord{f.Name, notice.Data})
		}
	}
	if a.Main == nil {
		return nil, errors.New("备份缺少成功的原始角色主响应；报告或场景索引不能替代账号身份")
	}
	a.decodedBytes = decoded
	if err = a.readOwnScenes(members); err != nil {
		return nil, err
	}
	if err = a.readLifeHistory(members); err != nil {
		return nil, err
	}
	if err = a.readSocialLists(members); err != nil {
		return nil, err
	}
	if err = a.readProgressEvidence(members); err != nil {
		return nil, err
	}
	if f := members["world-level-evidence.json"]; f != nil {
		raw, readErr := boundedRead(f, 4096)
		if readErr != nil {
			return nil, readErr
		}
		var meta struct {
			Format   string                      `json:"format"`
			UID      uint32                      `json:"uid"`
			PlayerID uint32                      `json:"player_id"`
			MainSHA  string                      `json:"main_sha256"`
			WorldSHA string                      `json:"world_level_sha256"`
			Manual   *model.WorldLevelCorrection `json:"manual_world_level_correction,omitempty"`
		}
		if json.Unmarshal(raw, &meta) != nil || meta.Format != "journey.world-level-evidence.v1" || meta.UID != a.UID || meta.PlayerID != a.PlayerID || len(a.Records) != 2 {
			return nil, errors.New("世界等级补充证据身份或格式不一致")
		}
		seenMain, seenWorld := false, false
		for _, r := range a.Records {
			expected := ""
			switch m := r.Message.(type) {
			case *wire.PlayerMainDataRsp:
				seenMain = true
				expected = meta.MainSHA
			case *wire.WorldLevelAchieveListRsp:
				seenWorld = m.Status == 1
				expected = meta.WorldSHA
			default:
				return nil, errors.New("世界等级补充档包含其他业务响应")
			}
			body, e := boundedRead(members[r.Source], maxMessage)
			if e != nil {
				return nil, e
			}
			sum := sha256.Sum256(body)
			if hex.EncodeToString(sum[:]) != expected {
				return nil, errors.New("世界等级原始响应散列不一致")
			}
		}
		if !seenMain || !seenWorld {
			return nil, errors.New("世界等级补充档缺少成功的原始响应")
		}
		if meta.Manual != nil {
			m := meta.Manual
			if m.Kind != "user-authorized/manual" || m.OwnerUID != a.UID || len(m.Note) == 0 || len(m.Note) > 512 || len(m.Unlocked) == 0 || len(m.Unlocked) > 32 || len(m.Achieves) == 0 || len(m.Achieves) > 64 {
				return nil, errors.New("人工世界等级修正身份、范围或说明无效")
			}
			known := map[uint32]bool{}
			for _, r := range a.Records {
				if w, ok := r.Message.(*wire.WorldLevelAchieveListRsp); ok {
					for _, v := range w.Achieves {
						known[v.GetAchieveId()] = true
					}
				}
			}
			levels, conditions := map[uint32]bool{}, map[uint32]bool{}
			for _, level := range m.Unlocked {
				if level == 0 || level > 100 || levels[level] {
					return nil, errors.New("人工世界等级修正包含无效或重复等级")
				}
				levels[level] = true
			}
			for _, v := range m.Achieves {
				if v == nil || !known[v.GetAchieveId()] || v.GetCount() != 1 || conditions[v.GetAchieveId()] {
					return nil, errors.New("人工世界等级修正只能补充原世界等级列表中的条件")
				}
				conditions[v.GetAchieveId()] = true
			}
			a.WorldLevelManual = m
		}
		markerSHA := sha256.Sum256(raw)
		a.WorldLevelMarkerSHA = hex.EncodeToString(markerSHA[:])
		a.WorldLevelOnly = true
	}
	return a, nil
}

// Generated message names share the same protobuf package.
func protoreflectName(s string) protoreflect.FullName { return protoreflect.FullName(s) }

func (a *Archive) readOwnScenes(members map[string]*zip.File) error {
	for _, name := range []string{"own-scenes/index.json", "export/own-scenes/index.json"} {
		f := members[name]
		if f == nil {
			continue
		}
		b, err := boundedRead(f, 2<<20)
		if err != nil {
			return err
		}
		var index struct {
			Schema   int    `json:"schema_version"`
			Kind     string `json:"kind"`
			Identity struct {
				PlayerID uint32  `json:"player_id"`
				UID      *uint32 `json:"uid"`
			} `json:"identity"`
			Snapshots []struct {
				Source  string `json:"source"`
				Notice  *bool  `json:"notice"`
				SceneID uint32 `json:"scene_id"`
				Digest  string `json:"digest"`
			} `json:"snapshots"`
		}
		if json.Unmarshal(b, &index) != nil || index.Schema != 1 || index.Kind != "own_scene_collection" || index.Identity.PlayerID != a.PlayerID || (index.Identity.UID != nil && *index.Identity.UID != a.UID) {
			return errors.New("本人场景索引与原始账号身份不一致")
		}
		if len(index.Snapshots) > 10000 {
			return errors.New("本人场景快照过多")
		}
		seen := map[string]string{}
		for _, row := range index.Snapshots {
			if row.Notice == nil || row.SceneID == 0 || len(row.Digest) != 64 {
				return errors.New("本人场景索引缺少类型或摘要")
			}
			if _, err := hex.DecodeString(row.Digest); err != nil {
				return errors.New("本人场景摘要格式无效")
			}
			source := row.Source
			if path.Dir(name) == "export/own-scenes" {
				source = "export/" + source
			}
			f := members[source]
			if f == nil {
				return errors.New("本人场景索引引用了缺失文件")
			}
			signature := fmt.Sprintf("%d/%t/%s", row.SceneID, *row.Notice, row.Digest)
			if previous, ok := seen[source]; ok {
				if previous != signature {
					return errors.New("本人场景索引有冲突引用")
				}
				continue
			}
			seen[source] = signature
			a.decodedBytes += f.UncompressedSize64
			if a.decodedBytes > maxArchive {
				return errors.New("场景响应总量超过处理上限")
			}
			b, err := boundedRead(f, maxMessage)
			if err != nil {
				return err
			}
			var scene *wire.SceneData
			if *row.Notice {
				notice := &wire.SceneDataNotice{}
				err = pb.Unmarshal(b, notice)
				scene = notice.Data
			} else {
				scene = &wire.SceneData{}
				err = pb.Unmarshal(b, scene)
			}
			if err != nil || scene == nil || scene.SceneId != row.SceneID || !a.Owns(scene) {
				return errors.New("本人场景文件的类型或归属无效")
			}
			canonical, _ := pb.MarshalOptions{Deterministic: true}.Marshal(scene)
			sum := sha256.Sum256(canonical)
			if row.Digest != "" && row.Digest != hex.EncodeToString(sum[:]) {
				producer, err := collectorSceneBytes(scene.ProtoReflect(), 0)
				if err != nil {
					return err
				}
				sum = sha256.Sum256(producer)
				if row.Digest != hex.EncodeToString(sum[:]) {
					return errors.New("本人场景摘要校验失败")
				}
			}
			a.Scenes = append(a.Scenes, SceneRecord{source, scene})
		}
	}
	return nil
}
func (a *Archive) Owns(scene *wire.SceneData) bool {
	return scene.ChannelId == a.PlayerID || (scene.ChannelId == 0 && scene.ChannelLabel == a.UID)
}
