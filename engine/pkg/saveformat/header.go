// Package saveformat defines the shared player-save envelope used by the game and the offline importer.
package saveformat

import "fmt"

const Current uint32 = 1

type Header struct {
	SchemaVersion    uint32 `json:"schemaVersion,omitempty"`
	MinWriterVersion uint32 `json:"minWriterVersion,omitempty"`
}

// Version zero denotes a legacy save written before the envelope existed.
func (h Header) Validate() error {
	if h.SchemaVersion > Current || h.MinWriterVersion > Current || h.MinWriterVersion > h.SchemaVersion {
		return fmt.Errorf("存档版本不兼容（格式 %d，最低写入版本 %d，本引擎 %d）", h.SchemaVersion, h.MinWriterVersion, Current)
	}
	return nil
}
