package auth

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type directFixture struct {
	s               *Service
	file            string
	old, credential string
	directRegistry
}

func freshCode(t *testing.T) (string, string) {
	t.Helper()
	v, d, err := newSecret()
	if err != nil {
		t.Fatal(err)
	}
	return v, hex.EncodeToString(d[:])
}
func makeFixture(t *testing.T) *directFixture {
	t.Helper()
	file := filepath.Join(t.TempDir(), "accounts.json")
	key, err := CreateAccount(file, 22)
	if err != nil {
		t.Fatal(err)
	}
	service, err := New(file)
	if err != nil {
		t.Fatal(err)
	}
	secret, alias := freshCode(t)
	_, id := freshCode(t)
	parent, _ := secretDigest(key)
	pub, _, err := newSecret()
	if err != nil {
		t.Fatal(err)
	}
	material, _ := base64.RawURLEncoding.DecodeString(pub)
	registry := directRegistry{
		Version: 1, MasterID: id,
		Server:  directServer{"Demo", "http://127.0.0.1:20010", "http://127.0.0.1:20011", "127.0.0.1:20012", base64.StdEncoding.EncodeToString(material)},
		PC:      []directProfile{{"cn-pc", "2026-10-21-14-05-50", "/manifest.json", "2026-11-25-19-54-41"}, {"cn-bilibili-pc", "2026-10-21-14-06-13", "/releases/cn-bilibili-pc/manifest.json", "2026-11-25-19-54-31"}},
		Android: []directProfile{{"cn-android", "2026-10-21-14-08-39", "/releases/cn-android/manifest.json", "2026-11-25-19-55-01"}},
		Keys:    []directRecord{{22, "旅人", hex.EncodeToString(parent[:]), alias, base64.RawURLEncoding.EncodeToString(material[:16]), false}},
	}
	fixture := &directFixture{s: service, file: file + ".codes.json", old: key, credential: secret, directRegistry: registry}
	fixture.publish(t)
	return fixture
}
func assetJSON(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return data
}
func saveRegistry(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path+".new", data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".new", path); err != nil {
		t.Fatal(err)
	}
}
func (d *directFixture) publish(t *testing.T) {
	t.Helper()
	saveRegistry(t, d.file, assetJSON(t, d.directRegistry))
}
func reply(h http.HandlerFunc, auth string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/", nil)
	r.Header.Set("Authorization", "Bearer "+auth)
	h(w, r)
	return w
}
func checkStatus(t *testing.T, h http.HandlerFunc, auth string, status int) []byte {
	t.Helper()
	w := reply(h, auth)
	if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("got HTTP %d, expected %d", w.Code, status)
	}
	return w.Body.Bytes()
}
func (d *directFixture) accepts(t *testing.T, credential string, want bool) {
	t.Helper()
	h := d.s.Connection(false)
	if want {
		checkStatus(t, h, credential, 200)
	} else {
		checkStatus(t, h, credential, 401)
	}
	raw, ok := secretDigest(credential)
	if !ok || (d.s.account(raw) != 0) != want {
		t.Fatal("credential lookup differed from profile API")
	}
}

func TestDirectPlatformProfilesAndTickets(t *testing.T) {
	d := makeFixture(t)
	for _, mobile := range []bool{false, true} {
		h := d.s.Connection(mobile)
		checkStatus(t, h, d.old, 401)
		other, _ := freshCode(t)
		checkStatus(t, h, other, 401)
		checkStatus(t, h, "", 401)
		got := checkStatus(t, h, d.credential, 200)
		var wire directResponse
		if readJSON(bytes.NewReader(got), &wire) != nil || wire.Format != "overfield.connection.v1" || wire.Player.UID != 22 || wire.Player.Name != "旅人" || wire.Server != d.Server {
			t.Fatal("profile changed")
		}
		if mobile && (len(wire.Profiles) != 1 || wire.Profiles[0].Channel != "cn-android") {
			t.Fatal("mobile channel changed")
		}
		if !mobile && (len(wire.Profiles) != 2 || wire.Profiles[0].Channel != "cn-pc" || wire.Profiles[1].Channel != "cn-bilibili-pc") {
			t.Fatal("pc channels changed")
		}
		for _, key := range []string{d.MasterID, d.credential, d.old, d.Keys[0].Parent, d.Keys[0].Digest, d.Keys[0].Salt, "access_code", "tls_ca", "master_id"} {
			if bytes.Contains(got, []byte(key)) {
				t.Fatal("private field in output")
			}
		}
	}
	// Issuing a native ticket and a transport ticket remains independent.
	var game, transport sessionResponse
	if json.Unmarshal(checkStatus(t, d.s.Issue, d.credential, 200), &game) != nil || json.Unmarshal(checkStatus(t, d.s.IssueTransport, d.credential, 200), &transport) != nil {
		t.Fatal("ticket")
	}
	checkStatus(t, d.s.Connection(true), d.credential, 200)
	checkStatus(t, d.s.Issue, d.old, 429)
	if game.UID != "22" || transport.UID != "22" || d.s.ConsumeTransport(game.UID, game.Token) || !d.s.ConsumeTransport(transport.UID, transport.Token) || !d.s.consume(checkRequest{game.UID, game.Token}) {
		t.Fatal("ticket scope")
	}
	if d.s.ConsumeTransport(transport.UID, transport.Token) || d.s.consume(checkRequest{game.UID, game.Token}) {
		t.Fatal("one-time ticket reused")
	}
	d.Android = []directProfile{}
	d.publish(t)
	checkStatus(t, d.s.Connection(true), d.credential, 409)
	checkStatus(t, d.s.Connection(false), d.credential, 200)
}
func TestDirectReplacementRevocationAndOldCredentials(t *testing.T) {
	d := makeFixture(t)
	d.accepts(t, d.credential, true)
	d.Keys[0].Disabled = true
	d.publish(t)
	d.accepts(t, d.credential, false)
	checkStatus(t, d.s.IssueTransport, d.credential, 401)
	checkStatus(t, d.s.Issue, d.credential, 401)
	d.Keys[0].Disabled = false
	code, alias := freshCode(t)
	d.Keys[0].Digest = alias
	d.publish(t)
	d.accepts(t, d.credential, false)
	d.accepts(t, code, true)
	if err := os.Remove(d.file); err != nil {
		t.Fatal(err)
	}
	d.accepts(t, code, false)
	checkStatus(t, d.s.Issue, d.old, 200)
	checkStatus(t, d.s.IssueTransport, d.old, 200)
	d.publish(t)
	d.accepts(t, code, true)
	_, replacement := freshCode(t)
	saveRegistry(t, d.s.accountsPath, assetJSON(t, []account{{22, replacement}}))
	d.accepts(t, code, false)
	saveRegistry(t, d.s.accountsPath, assetJSON(t, []account{{42, d.Keys[0].Parent}}))
	d.accepts(t, code, false)
	saveRegistry(t, d.s.accountsPath, []byte("[]"))
	d.accepts(t, code, false)
}
func TestDirectCorruptRegistryFailClosed(t *testing.T) {
	d := makeFixture(t)
	d.accepts(t, d.credential, true)
	raw, _ := secretDigest(d.old)
	for _, m := range []struct {
		name   string
		change func(*directRegistry)
	}{
		{"version", func(r *directRegistry) { r.Version++ }},
		{"mixed", func(r *directRegistry) { r.PC = append(r.PC, r.Android[0]) }},
		{"resource", func(r *directRegistry) { r.Android[0].Resources = r.PC[0].Resources }},
		{"path", func(r *directRegistry) { r.PC[0].Path = r.Android[0].Path }},
		{"wrong origin", func(r *directRegistry) { r.Server.API = "http://192.0.2.1" }},
		{"inline credentials", func(r *directRegistry) { r.Server.Dispatch = "https://invalid@example.invalid" }},
		{"port", func(r *directRegistry) { r.Server.Gateway = "127.0.0.1:75535" }},
		{"invalid id", func(r *directRegistry) { r.MasterID = "bad" }},
		{"duplicate", func(r *directRegistry) { r.Keys = append(r.Keys, r.Keys[0]) }},
		{"old as new", func(r *directRegistry) { r.Keys[0].Digest = r.Keys[0].Parent }},
		{"bad salt", func(r *directRegistry) { r.Keys[0].Salt = "bad" }},
		{"no keys", func(r *directRegistry) { r.Keys = nil }},
	} {
		t.Run(m.name, func(t *testing.T) {
			var copy directRegistry
			if err := json.Unmarshal(assetJSON(t, d.directRegistry), &copy); err != nil {
				t.Fatal(err)
			}
			m.change(&copy)
			saveRegistry(t, d.file, assetJSON(t, copy))
			d.accepts(t, d.credential, false)
			if d.s.account(raw) != 22 {
				t.Fatal("legacy credential unavailable")
			}
		})
	}
	normal := assetJSON(t, d.directRegistry)
	for _, bad := range [][]byte{
		[]byte("!"), append(normal, []byte("{}")...),
		bytes.Replace(normal, []byte("\"version\": 1,"), []byte("\"version\": 1, \"version\": 1,"), 1),
		bytes.Replace(normal, []byte("\"disabled\": false"), []byte("\"disabled\": null"), 1),
		bytes.Replace(normal, []byte("\"disabled\": false"), []byte("\"Disabled\": false"), 1),
		bytes.Replace(normal, []byte("\"disabled\": false"), []byte("\"unknown\": false"), 1),
	} {
		saveRegistry(t, d.file, bad)
		d.accepts(t, d.credential, false)
		if d.s.account(raw) != 22 {
			t.Fatal("legacy credential lost")
		}
	}
	d.publish(t)
	d.accepts(t, d.credential, true)
}
func TestDirectIndependentAccountsAndEqualSizeReplacement(t *testing.T) {
	d := makeFixture(t)
	additional, err := CreateAccount(d.s.accountsPath, 53)
	if err != nil {
		t.Fatal(err)
	}
	second, _ := secretDigest(additional)
	code, hash := freshCode(t)
	d.Keys = append(d.Keys, directRecord{53, "乙", hex.EncodeToString(second[:]), hash, d.Keys[0].Salt, false})
	d.publish(t)
	d.accepts(t, code, true)
	d.Keys[0].Disabled = true
	d.publish(t)
	d.accepts(t, d.credential, false)
	d.accepts(t, code, true)
	// The application uses atomic replacements, sometimes with identical timestamps.
	now := time.Now().Truncate(time.Second)
	if err = os.Chtimes(d.file, now, now); err != nil {
		t.Fatal(err)
	}
	d.accepts(t, code, true)
	newCode, newHash := freshCode(t)
	d.Keys[1].Digest = newHash
	d.publish(t)
	if err = os.Chtimes(d.file, now, now); err != nil {
		t.Fatal(err)
	}
	d.accepts(t, code, false)
	d.accepts(t, newCode, true)
	if err = os.Remove(d.s.accountsPath); err != nil {
		t.Fatal(err)
	}
	d.accepts(t, newCode, false)
}
func TestDirectRequestBoundaries(t *testing.T) {
	d := makeFixture(t)
	h := d.s.Connection(false)
	for i, tc := range []struct {
		method, path, body string
		duplicate          bool
		status             int
	}{
		{"POST", "/", "payload", false, 400}, {"POST", "/?x=1", "", false, 400},
		{"POST", "/", "", true, 401}, {"GET", "/", "", false, 405},
	} {
		r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		w := httptest.NewRecorder()
		r.Header.Set("Authorization", "Bearer "+d.credential)
		if tc.duplicate {
			r.Header.Add("Authorization", "Bearer "+d.credential)
		}
		h(w, r)
		if w.Code != tc.status {
			t.Fatalf("case %d got %d", i, w.Code)
		}
	}
}
func TestDirectConcurrentLookups(t *testing.T) {
	d := makeFixture(t)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(mobile bool) {
			defer wg.Done()
			for j := 0; j < 15; j++ {
				if w := reply(d.s.Connection(mobile), d.credential); w.Code != 200 {
					t.Error("profile missing")
					return
				}
			}
		}(i%2 == 0)
	}
	wg.Wait()
}
func TestDirectRegistryCapacity(t *testing.T) {
	d := makeFixture(t)
	for n := 1; n < maxAccounts; n++ {
		_, digest := freshCode(t)
		_, parent := freshCode(t)
		d.Keys = append(d.Keys, directRecord{uint32(n + 22), fmt.Sprintf("玩家%s", strconv.Itoa(n)), parent, digest, d.Keys[0].Salt, false})
	}
	d.publish(t)
	d.accepts(t, d.credential, true)
	if len(d.s.direct.byDigest) != maxAccounts {
		t.Fatal("registry should fit all accounts")
	}
}
