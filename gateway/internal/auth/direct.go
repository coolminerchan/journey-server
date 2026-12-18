package auth

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The desktop manager replaces this optional file atomically. It never
// supplies a second account database: a code always refers to an existing,
// current pair (UID, parent digest) in the ordinary account registry.
const maxDirectBytes = 8 << 20

type directDigest = [sha256.Size]byte

type directServer struct {
	Name      string `json:"name"`
	API       string `json:"api"`
	Dispatch  string `json:"dispatch"`
	Gateway   string `json:"gateway"`
	PublicKey string `json:"public_key"`
}
type directProfile struct {
	Channel   string `json:"channel"`
	Program   string `json:"client_version"`
	Path      string `json:"manifest_path"`
	Resources string `json:"resource_version"`
}
type directRecord struct {
	UID      uint32 `json:"uid"`
	Name     string `json:"name"`
	Parent   string `json:"parent"`
	Digest   string `json:"digest"`
	Salt     string `json:"salt"`
	Disabled bool   `json:"disabled"`
}
type directRegistry struct {
	Version  int             `json:"version"`
	MasterID string          `json:"master_id"`
	Server   directServer    `json:"server"`
	PC       []directProfile `json:"pc"`
	Android  []directProfile `json:"android"`
	Keys     []directRecord  `json:"keys"`
}

// The wire object contains only public connection information and the
// authenticated player's identity. Do not send the private registry or any
// credential back to a caller, including a successfully authorized caller.
type directPlayer struct {
	UID  uint32 `json:"uid"`
	Name string `json:"name"`
}
type directResponse struct {
	Format   string          `json:"format"`
	Server   directServer    `json:"server"`
	Player   directPlayer    `json:"player"`
	Profiles []directProfile `json:"profiles"`
}
type directIdentity struct {
	player directPlayer
	parent directDigest
}
type directCache struct {
	info        os.FileInfo
	server      directServer
	pc, android []directProfile
	byDigest    map[directDigest]directIdentity
}

func sameDirectFile(a, b os.FileInfo) bool {
	return a != nil && b != nil && a.Mode().IsRegular() && b.Mode().IsRegular() &&
		os.SameFile(a, b) && a.ModTime().Equal(b.ModTime()) && a.Size() == b.Size()
}

func directHash(s string) (directDigest, bool) {
	var v directDigest
	if len(s) != 64 || s != strings.ToLower(s) {
		return v, false
	}
	n, err := hex.Decode(v[:], []byte(s))
	return v, err == nil && n == len(v)
}
func directName(s string) bool {
	return utf8.RuneCountInString(s) <= 80 && strings.IndexFunc(s, unicode.IsControl) < 0
}
func directPort(port string) bool {
	n, err := strconv.ParseUint(port, 10, 16)
	return err == nil && n > 0 && strconv.FormatUint(n, 10) == port
}

var directHost = regexp.MustCompile(`^[A-Za-z0-9.-]{1,253}$`)

func validHost(host string) bool {
	return net.ParseIP(host) != nil || directHost.MatchString(host)
}
func directOrigin(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || !validHost(u.Hostname()) || raw != u.Scheme+"://"+u.Host || strings.HasSuffix(u.Host, ":") {
		return false
	}
	return (u.Scheme == "https" || (u.Scheme == "http" && u.Hostname() == "127.0.0.1")) &&
		(u.Port() == "" || directPort(u.Port()))
}
func (s directServer) valid() bool {
	host, port, err := net.SplitHostPort(s.Gateway)
	key, e := base64.StdEncoding.Strict().DecodeString(s.PublicKey)
	return err == nil && directPort(port) && validHost(host) && s.Name != "" && directName(s.Name) &&
		directOrigin(s.API) && directOrigin(s.Dispatch) && e == nil && len(key) == 32 && len(s.PublicKey) == 44
}

var directVersion = regexp.MustCompile(`^\d{4}(-\d{2}){5}$`)

func directProfiles(rows []directProfile, mobile bool) bool {
	seen := make(map[string]bool)
	if rows == nil || len(rows) > 2 {
		return false
	}
	for _, p := range rows {
		if seen[p.Channel] || !directVersion.MatchString(p.Program) || !directVersion.MatchString(p.Resources) {
			return false
		}
		seen[p.Channel] = true
		normal := "/releases/" + p.Channel + "/manifest.json"
		if mobile {
			if p.Channel != "cn-android" || p.Path != normal || p.Program != "2026-10-21-14-08-39" || p.Resources != "2026-11-25-19-55-01" {
				return false
			}
		} else if (p.Channel != "cn-pc" && p.Channel != "cn-bilibili-pc") || (p.Path != normal && p.Path != "/manifest.json") {
			return false
		}
	}
	return true
}

// A duplicate field, a missing "disabled" field, or a second spelling with
// different letter case must never change the meaning of the registry.
// Count fields for each object shape and let readJSON reject unknown names.
func directShape(data []byte) bool {
	dec := json.NewDecoder(bytes.NewReader(data))
	var inspect func(depth int, fields int) bool
	inspect = func(depth int, fields int) bool {
		if depth > 3 {
			return false
		}
		token, err := dec.Token()
		if err != nil || token == nil {
			return false
		}
		switch token {
		case json.Delim('{'):
			if fields <= 0 {
				return false
			}
			seen := make(map[string]bool, fields)
			for dec.More() {
				k, e := dec.Token()
				name, ok := k.(string)
				if e != nil || !ok || seen[name] || name != strings.ToLower(name) || len(seen) >= fields {
					return false
				}
				seen[name] = true
				child := 0
				switch name {
				case "server":
					child = 5
				case "pc", "android":
					child = -4
				case "keys":
					child = -6
				}
				if !inspect(depth+1, child) {
					return false
				}
			}
			t, e := dec.Token()
			return e == nil && t == json.Delim('}') && len(seen) == fields
		case json.Delim('['):
			if fields >= 0 {
				return false
			}
			for count := 0; dec.More(); count++ {
				if count >= maxAccounts || !inspect(depth+1, -fields) {
					return false
				}
			}
			t, e := dec.Token()
			return e == nil && t == json.Delim(']')
		default:
			return fields == 0
		}
	}
	return inspect(0, 6)
}

func parseDirect(data []byte) (directCache, bool) {
	var rows directRegistry
	if !utf8.Valid(data) || !directShape(data) || readJSON(bytes.NewReader(data), &rows) != nil || rows.Version != 1 ||
		!rows.Server.valid() || !directProfiles(rows.PC, false) || !directProfiles(rows.Android, true) ||
		rows.Keys == nil || len(rows.Keys) > maxAccounts {
		return directCache{}, false
	}
	if _, ok := directHash(rows.MasterID); !ok {
		return directCache{}, false
	}
	out := directCache{server: rows.Server, pc: rows.PC, android: rows.Android, byDigest: make(map[directDigest]directIdentity, len(rows.Keys))}
	ids := make(map[uint32]bool, len(rows.Keys))
	used := make(map[directDigest]bool, 2*len(rows.Keys))
	for _, r := range rows.Keys {
		digest, valid := directHash(r.Digest)
		parent, ok := directHash(r.Parent)
		salt, err := base64.RawURLEncoding.Strict().DecodeString(r.Salt)
		if !valid || !ok || r.UID == 0 || !directName(r.Name) || ids[r.UID] || digest == parent || used[digest] || used[parent] ||
			err != nil || len(salt) != 16 || len(r.Salt) != 22 {
			return directCache{}, false
		}
		ids[r.UID], used[digest], used[parent] = true, true, true
		if !r.Disabled {
			out.byDigest[digest] = directIdentity{directPlayer{r.UID, r.Name}, parent}
		}
	}
	return out, true
}

// Called while accountMu is held. Never fall back to an old code when a
// replacement is invalid or inaccessible. A stable malformed file is cached as
// an empty result so repeated requests cannot trigger repeated full decoding.
func (s *Service) refreshDirectLocked() {
	path := s.accountsPath + ".codes.json"
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() < 2 || info.Size() > maxDirectBytes {
		s.direct = directCache{}
		return
	}
	if sameDirectFile(info, s.direct.info) {
		return
	}
	s.direct = directCache{}
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !sameDirectFile(info, opened) {
		return
	}
	data, err := io.ReadAll(io.LimitReader(f, maxDirectBytes+1))
	if err != nil || int64(len(data)) != info.Size() {
		return
	}
	updated, ok := parseDirect(data)
	after, err := os.Lstat(path)
	if err != nil || !sameDirectFile(info, after) {
		return
	}
	if ok {
		s.direct = updated
	}
	s.direct.info = after
}

// Verify the current account binding on every request, even when the code
// list is cached. A removed account or a rotated original Key invalidates the
// derived credential without changing other players' access.
func (s *Service) directPlayerLocked(digest directDigest) directPlayer {
	if s.accounts[digest] != 0 {
		return directPlayer{}
	}
	s.refreshDirectLocked()
	row, ok := s.direct.byDigest[digest]
	if !ok || s.accounts[row.parent] != row.player.UID {
		return directPlayer{}
	}
	return row.player
}

func (s *Service) directLookup(digest directDigest, mobile bool) directResponse {
	s.accountMu.Lock()
	defer s.accountMu.Unlock()
	if s.refreshAccounts() != nil {
		return directResponse{}
	}
	player := s.directPlayerLocked(digest)
	if player.UID == 0 {
		return directResponse{}
	}
	rows := s.direct.pc
	if mobile {
		rows = s.direct.android
	}
	return directResponse{"overfield.connection.v1", s.direct.server, player, rows}
}

// Connection supplies a platform-specific profile. Looking up a profile
// neither issues a game ticket nor consumes the player's existing one.
func (s *Service) Connection(mobile bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !requirePost(w, r) {
			return
		}
		if r.URL.RawQuery != "" || r.URL.ForceQuery || r.ContentLength > 0 {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "unexpected request data"})
			return
		}
		if r.ContentLength < 0 {
			part, err := io.ReadAll(io.LimitReader(r.Body, 1))
			if err != nil || len(part) != 0 {
				writeJSON(w, http.StatusBadRequest, errorResponse{Error: "unexpected request data"})
				return
			}
		}
		var out directResponse
		if h := r.Header.Values("Authorization"); len(h) == 1 {
			scheme, token, ok := strings.Cut(h[0], " ")
			if ok && strings.EqualFold(scheme, "Bearer") {
				if digest, valid := secretDigest(token); valid {
					out = s.directLookup(digest, mobile)
				}
			}
		}
		if out.Player.UID == 0 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "invalid access code"})
			return
		}
		if len(out.Profiles) == 0 {
			writeJSON(w, http.StatusConflict, errorResponse{Error: "channel unavailable"})
			return
		}
		writeJSON(w, http.StatusOK, out)
	}
}
