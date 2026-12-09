package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const (
	secretSize      = 32
	maxAccounts     = 10000
	maxAccountsSize = 2 << 20
)

type account struct {
	UID          uint32 `json:"uid"`
	InviteSHA256 string `json:"invite_sha256"`
}

func loadAccounts(path string) ([]account, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	stat, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !stat.Mode().IsRegular() || stat.Size() > maxAccountsSize {
		return nil, errors.New("accounts must be a regular JSON file up to 2 MiB")
	}

	var accounts []account
	if err := readJSON(io.LimitReader(file, maxAccountsSize+1), &accounts); err != nil {
		return nil, errors.New("accounts file must contain one JSON array of accounts")
	}
	if accounts == nil || len(accounts) > maxAccounts {
		return nil, errors.New("accounts file must contain an array of at most 10000 accounts")
	}

	uids := make(map[uint32]bool, len(accounts))
	digests := make(map[[sha256.Size]byte]bool, len(accounts))
	for i, entry := range accounts {
		var digest [sha256.Size]byte
		if len(entry.InviteSHA256) != hex.EncodedLen(len(digest)) {
			return nil, fmt.Errorf("account %d has an invalid invite digest", i+1)
		}
		n, err := hex.Decode(digest[:], []byte(entry.InviteSHA256))
		if entry.UID == 0 || err != nil || n != len(digest) || uids[entry.UID] || digests[digest] {
			return nil, fmt.Errorf("account %d has an invalid or repeated UID or invite digest", i+1)
		}
		uids[entry.UID] = true
		digests[digest] = true
	}
	return accounts, nil
}

// CreateAccount creates a persistent access code for a new UID and returns it once.
// Only its digest is written to accountsPath.
func CreateAccount(accountsPath string, uid uint32) (inviteCode string, err error) {
	return createAccount(accountsPath, uid, "")
}

// RegisterAccount applies a preallocated credential once. Retrying a remote
// registration can recover a lost response without resetting an existing key.
func RegisterAccount(accountsPath string, uid uint32, credential string) error {
	if _, ok := secretDigest(credential); !ok {
		return errors.New("invalid registration credential")
	}
	_, err := createAccount(accountsPath, uid, credential)
	return err
}

func createAccount(accountsPath string, uid uint32, credential string) (inviteCode string, err error) {
	if accountsPath == "" || uid == 0 {
		return "", errors.New("account file path and nonzero UID are required")
	}
	accountsPath, err = filepath.Abs(accountsPath)
	if err != nil {
		return "", err
	}
	dir := filepath.Dir(accountsPath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}

	// Serialize admin updates across processes. The staging file lives in the
	// same directory, so a failed write leaves the previous store intact.
	lock := accountsPath + ".lock"
	if err := os.Mkdir(lock, 0700); err != nil {
		return "", fmt.Errorf("cannot acquire account store lock: %w", err)
	}
	defer os.Remove(lock)

	accounts, err := loadAccounts(accountsPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	digest, supplied := secretDigest(credential)
	encoded := hex.EncodeToString(digest[:])
	for _, entry := range accounts {
		if entry.UID == uid {
			if supplied && entry.InviteSHA256 == encoded {
				return credential, nil
			}
			return "", fmt.Errorf("UID %d already has an account", uid)
		}
		if supplied && entry.InviteSHA256 == encoded {
			return "", errors.New("registration credential already belongs to another account")
		}
	}
	if len(accounts) >= maxAccounts {
		return "", errors.New("account limit reached")
	}

	if !supplied {
		credential, digest, err = newSecret()
		if err != nil {
			return "", err
		}
		encoded = hex.EncodeToString(digest[:])
	}
	accounts = append(accounts, account{UID: uid, InviteSHA256: encoded})
	if err := writeAccounts(dir, accountsPath, accounts); err != nil {
		return "", err
	}
	return credential, nil
}

func writeAccounts(dir, path string, accounts []account) error {
	staged, err := os.CreateTemp(dir, ".accounts-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(staged.Name())
	defer staged.Close()

	encoder := json.NewEncoder(staged)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(accounts); err != nil {
		return err
	}
	if err := staged.Sync(); err != nil {
		return err
	}
	if err := staged.Close(); err != nil {
		return err
	}
	return os.Rename(staged.Name(), path)
}

func newSecret() (string, [sha256.Size]byte, error) {
	var raw [secretSize]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", [sha256.Size]byte{}, err
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), sha256.Sum256(raw[:]), nil
}

func secretDigest(code string) ([sha256.Size]byte, bool) {
	var raw [secretSize]byte
	encoding := base64.RawURLEncoding.Strict()
	if len(code) != encoding.EncodedLen(len(raw)) {
		return [sha256.Size]byte{}, false
	}
	n, err := encoding.Decode(raw[:], []byte(code))
	if err != nil || n != len(raw) {
		return [sha256.Size]byte{}, false
	}
	return sha256.Sum256(raw[:]), true
}
