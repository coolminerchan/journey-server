package saveimport

import (
	"bytes"
	"encoding/json"
	"errors"
	"sort"
)

// Preserve every untouched top-level value byte-for-byte, including unknown
// extension fields and their whitespace. Only the named module values change.
func patchJSONModules(raw []byte, updates map[string]json.RawMessage) ([]byte, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	token, e := decoder.Token()
	if e != nil || token != json.Delim('{') {
		return nil, errors.New("存档JSON根对象无效")
	}
	type edit struct {
		start, end int
		body       []byte
	}
	edits := []edit{}
	seen := map[string]bool{}
	count := 0
	for decoder.More() {
		key, e := decoder.Token()
		if e != nil {
			return nil, e
		}
		name, ok := key.(string)
		if !ok || seen[name] {
			return nil, errors.New("存档包含重复或无效JSON字段")
		}
		seen[name] = true
		count++
		start := int(decoder.InputOffset())
		for start < len(raw) && (raw[start] == ' ' || raw[start] == '\n' || raw[start] == '\r' || raw[start] == '\t') {
			start++
		}
		if start >= len(raw) || raw[start] != ':' {
			return nil, errors.New("存档JSON字段分隔无效")
		}
		start++
		for start < len(raw) && (raw[start] == ' ' || raw[start] == '\n' || raw[start] == '\r' || raw[start] == '\t') {
			start++
		}
		var value json.RawMessage
		if e = decoder.Decode(&value); e != nil {
			return nil, e
		}
		if next, ok := updates[name]; ok {
			edits = append(edits, edit{start, int(decoder.InputOffset()), next})
		}
	}
	if _, e = decoder.Token(); e != nil {
		return nil, e
	}
	close := int(decoder.InputOffset()) - 1
	missing := []string{}
	for key := range updates {
		if !seen[key] {
			missing = append(missing, key)
		}
	}
	sort.Strings(missing)
	var extra bytes.Buffer
	for _, key := range missing {
		if count > 0 {
			extra.WriteByte(',')
		}
		name, _ := json.Marshal(key)
		extra.Write(name)
		extra.WriteByte(':')
		extra.Write(updates[key])
		count++
	}
	if extra.Len() > 0 {
		edits = append(edits, edit{close, close, extra.Bytes()})
	}
	var out bytes.Buffer
	cursor := 0
	for _, change := range edits {
		out.Write(raw[cursor:change.start])
		out.Write(change.body)
		cursor = change.end
	}
	out.Write(raw[cursor:])
	return out.Bytes(), nil
}
