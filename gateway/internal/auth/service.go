// Package auth issues and verifies one-time game tickets for an invite-only deployment.
package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	ticketLifetime = 2 * time.Minute
	issueInterval  = time.Second
	maxCheckBody   = 1024
)

type ticket struct {
	digest  [sha256.Size]byte
	expires time.Time
}

type Service struct {
	direct       directCache
	accountsPath string
	accountsFile os.FileInfo
	accountMu    sync.Mutex
	accounts     map[[sha256.Size]byte]uint32
	accountUIDs  map[uint32]struct{}
	now          func() time.Time

	mu               sync.Mutex
	pending          map[uint32]ticket
	lastIssued       map[uint32]time.Time
	transportPending map[uint32]ticket
	transportIssued  map[uint32]time.Time
}

// New opens the private accounts registry. Replacements are validated before
// new authentications can use them. Tickets live only in this process.
func New(accountsPath string) (*Service, error) {
	service := &Service{
		accountsPath:     accountsPath,
		now:              time.Now,
		pending:          make(map[uint32]ticket),
		lastIssued:       make(map[uint32]time.Time),
		transportPending: make(map[uint32]ticket),
		transportIssued:  make(map[uint32]time.Time),
	}
	if err := service.refreshAccounts(); err != nil {
		return nil, fmt.Errorf("load accounts: %w", err)
	}
	return service, nil
}

// The caller holds accountMu, except during construction.
func (s *Service) refreshAccounts() error {
	info, err := os.Stat(s.accountsPath)
	if err != nil {
		return err
	}
	if s.accountsFile != nil && os.SameFile(info, s.accountsFile) && info.ModTime().Equal(s.accountsFile.ModTime()) &&
		info.Size() == s.accountsFile.Size() {
		return nil
	}
	accounts, err := loadAccounts(s.accountsPath)
	if err != nil {
		return err
	}
	after, err := os.Stat(s.accountsPath)
	if err != nil {
		return err
	}
	if !os.SameFile(info, after) || info.Size() != after.Size() || !info.ModTime().Equal(after.ModTime()) {
		return errors.New("account registry changed during read")
	}
	byDigest := make(map[[sha256.Size]byte]uint32, len(accounts))
	byUID := make(map[uint32]struct{}, len(accounts))
	for _, entry := range accounts {
		var digest [sha256.Size]byte
		// loadAccounts validated these digests.
		_, _ = hex.Decode(digest[:], []byte(entry.InviteSHA256))
		byDigest[digest] = entry.UID
		byUID[entry.UID] = struct{}{}
	}
	s.accounts, s.accountUIDs, s.accountsFile = byDigest, byUID, after
	return nil
}

func (s *Service) account(digest [sha256.Size]byte) uint32 {
	s.accountMu.Lock()
	defer s.accountMu.Unlock()
	if s.refreshAccounts() != nil {
		return 0
	}
	if uid := s.accounts[digest]; uid != 0 {
		return uid
	}
	return s.directPlayerLocked(digest).UID
}

func (s *Service) hasAccount(uid uint32) bool {
	s.accountMu.Lock()
	defer s.accountMu.Unlock()
	if s.refreshAccounts() != nil {
		return false
	}
	_, ok := s.accountUIDs[uid]
	return ok
}

type sessionResponse struct {
	UID       string    `json:"uid"`
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

// Issue accepts an account's persistent access code in the Authorization
// header. A new ticket supersedes any outstanding ticket for that account.
func (s *Service) Issue(w http.ResponseWriter, r *http.Request) {
	s.issueHTTP(w, r, false)
}

// IssueTransport grants a one-time ticket for the resumable HTTPS transport.
// These tickets never authorize a native game login.
func (s *Service) IssueTransport(w http.ResponseWriter, r *http.Request) {
	s.issueHTTP(w, r, true)
}

func (s *Service) issueHTTP(w http.ResponseWriter, r *http.Request, transport bool) {
	if !requirePost(w, r) {
		return
	}
	headers := r.Header.Values("Authorization")
	var uid uint32
	if len(headers) == 1 {
		scheme, code, found := strings.Cut(headers[0], " ")
		if found && strings.EqualFold(scheme, "Bearer") {
			if digest, valid := secretDigest(strings.TrimSpace(code)); valid {
				uid = s.account(digest)
			}
		}
	}
	if uid == 0 {
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "invalid access code"})
		return
	}

	response, status := s.issueScoped(uid, transport, false)
	switch status {
	case http.StatusTooManyRequests:
		w.Header().Set("Retry-After", "1")
		writeJSON(w, status, errorResponse{Error: "try again in a moment"})
	case http.StatusInternalServerError:
		writeJSON(w, status, errorResponse{Error: "could not issue session ticket"})
	default:
		writeJSON(w, status, response)
	}
}

func (s *Service) issue(uid uint32) (sessionResponse, int) {
	return s.issueScoped(uid, false, false)
}

func (s *Service) issueScoped(uid uint32, transport, delegated bool) (sessionResponse, int) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	pending, lastIssued := s.pending, s.lastIssued
	if transport {
		pending, lastIssued = s.transportPending, s.transportIssued
	}
	if !delegated && now.Before(lastIssued[uid].Add(issueInterval)) {
		return sessionResponse{}, http.StatusTooManyRequests
	}
	code, digest, err := newSecret()
	if err != nil {
		return sessionResponse{}, http.StatusInternalServerError
	}
	expires := now.Add(ticketLifetime)
	lastIssued[uid] = now
	pending[uid] = ticket{digest: digest, expires: expires}
	return sessionResponse{
		UID:       strconv.FormatUint(uint64(uid), 10),
		Token:     code,
		ExpiresAt: expires.UTC(),
	}, http.StatusOK
}

type checkRequest struct {
	UID   string `json:"uid"`
	Token string `json:"token"`
}

type checkResponse struct {
	Code int    `json:"code"`
	UID  string `json:"uid"`
}

// Check implements the Lolo 26.5 token verification callback. Mount it on a
// private listener. A failed validation deliberately returns a nonzero Lolo
// code in HTTP 200 so the gateway does not retry a rejected ticket.
func (s *Service) Check(w http.ResponseWriter, r *http.Request) {
	if !requirePost(w, r) {
		return
	}
	rejected := checkResponse{Code: 1}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		writeJSON(w, http.StatusForbidden, rejected)
		return
	}
	var request checkRequest
	r.Body = http.MaxBytesReader(w, r.Body, maxCheckBody)
	if err := readJSON(r.Body, &request); err != nil || !s.consume(request) {
		writeJSON(w, http.StatusOK, rejected)
		return
	}
	writeJSON(w, http.StatusOK, checkResponse{Code: 0, UID: request.UID})
}

func (s *Service) consume(request checkRequest) bool {
	return s.consumeScoped(request, false)
}

// ConsumeTransport is used only by the authenticated transport handshake.
func (s *Service) ConsumeTransport(uid, token string) bool {
	return s.consumeScoped(checkRequest{UID: uid, Token: token}, true)
}

// GameTicketForTransport delegates an already authenticated transport identity
// to the existing native verifier. It has no public HTTP route.
func (s *Service) GameTicketForTransport(uid string) (string, error) {
	value, err := strconv.ParseUint(uid, 10, 32)
	if err != nil || value == 0 || strconv.FormatUint(value, 10) != uid {
		return "", errors.New("invalid transport identity")
	}
	if !s.hasAccount(uint32(value)) {
		return "", errors.New("unknown transport identity")
	}
	response, status := s.issueScoped(uint32(value), false, true)
	if status != http.StatusOK {
		return "", errors.New("could not delegate game identity")
	}
	return response.Token, nil
}

func (s *Service) consumeScoped(request checkRequest, transport bool) bool {
	value, err := strconv.ParseUint(request.UID, 10, 32)
	if err != nil || value == 0 || request.UID != strconv.FormatUint(value, 10) {
		return false
	}
	digest, valid := secretDigest(request.Token)
	if !valid {
		return false
	}
	uid := uint32(value)

	s.mu.Lock()
	defer s.mu.Unlock()
	pool := s.pending
	if transport {
		pool = s.transportPending
	}
	pending, found := pool[uid]
	if !found {
		return false
	}
	if !s.now().Before(pending.expires) {
		delete(pool, uid)
		return false
	}
	if subtle.ConstantTimeCompare(pending.digest[:], digest[:]) != 1 {
		return false
	}
	delete(pool, uid)
	return true
}

type errorResponse struct {
	Error string `json:"error"`
}

func readJSON(reader io.Reader, output any) error {
	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(output); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return errors.New("expected exactly one JSON value")
	}
	return nil
}

func requirePost(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodPost {
		return true
	}
	w.Header().Set("Allow", http.MethodPost)
	writeJSON(w, http.StatusMethodNotAllowed, errorResponse{Error: "method not allowed"})
	return false
}

func writeJSON(w http.ResponseWriter, status int, result any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(result)
}
