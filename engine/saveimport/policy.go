package saveimport

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

func SetPolicy(instance, mode string) (any, error) {
	if mode != "original" && mode != "full" {
		return nil, errors.New("请选择保留原进度或全开放入口")
	}
	filename := filepath.Join(instance, "config.json")
	raw, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}
	var document map[string]json.RawMessage
	if err = json.Unmarshal(raw, &document); err != nil {
		return nil, err
	}
	var database struct {
		DSN string `json:"dsn"`
	}
	if err = json.Unmarshal(document["DB"], &database); err != nil {
		return nil, err
	}
	path := strings.Split(database.DSN, "?")[0]
	if !filepath.IsAbs(path) {
		path = filepath.Join(instance, path)
	}
	if err = checkOffline(path, instance); err != nil {
		return nil, err
	}
	release, err := LockDatabase(path)
	if err != nil {
		return nil, err
	}
	defer release()
	var game map[string]json.RawMessage
	json.Unmarshal(document["Game"], &game)
	if game == nil {
		game = map[string]json.RawMessage{}
	}
	game["EntranceMode"], _ = json.Marshal(mode)
	document["Game"], _ = json.Marshal(game)
	encoded, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return nil, err
	}
	pending, err := os.CreateTemp(instance, ".entrance-policy-*.json")
	if err != nil {
		return nil, err
	}
	defer os.Remove(pending.Name())
	if _, err = pending.Write(encoded); err != nil {
		pending.Close()
		return nil, err
	}
	if err = pending.Sync(); err != nil {
		pending.Close()
		return nil, err
	}
	pending.Close()
	if err = os.Rename(pending.Name(), filename); err != nil {
		return nil, err
	}
	return map[string]string{"entrance_mode": mode}, nil
}
