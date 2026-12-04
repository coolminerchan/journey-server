package saveimport

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

type importOperation struct{ instance, batch, step string }

var importUUID = regexp.MustCompile("^[0-9a-f]{32}$")
var stepID = regexp.MustCompile("^[0-9]{1,6}[.][0-9]{1,3}-(apply|social-apply|world-apply)$")

func (p *Plan) bindOperation(instance, instanceID, batch, step, action string) error {
	if instanceID == "" && batch == "" && step == "" {
		return nil
	}
	if !importUUID.MatchString(instanceID) || !importUUID.MatchString(batch) || !stepID.MatchString(step) {
		return errors.New("导入事务标识无效")
	}
	expected := stepID.FindStringSubmatch(step)
	if expected[1] != action {
		return errors.New("导入步骤与操作不一致")
	}
	path := filepath.Join(filepath.Dir(filepath.Clean(instance)), "server-instance.json")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4096 {
		return errors.New("无法验证服务实例标识")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var marker struct {
		ID     string `json:"instance_id"`
		Schema int    `json:"schema"`
	}
	if json.Unmarshal(b, &marker) != nil || marker.Schema != 1 || marker.ID != instanceID {
		return errors.New("目标服务实例已变化")
	}
	p.operation = &importOperation{instanceID, batch, step}
	return nil
}

func (p *Plan) existingReceipt(database string) (map[string]any, error) {
	if p.operation == nil {
		return nil, nil
	}
	db, err := openDB(database, "ro")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	var found int
	if err = db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name='of_import_receipt'").Scan(&found); err != nil || found == 0 {
		return nil, err
	}
	op := p.operation
	var body []byte
	var source string
	err = db.QueryRow("SELECT source_sha256,receipt_json FROM of_import_receipt WHERE instance_id=? AND batch_id=? AND step_id=? AND uid=?", op.instance, op.batch, op.step, p.UID).Scan(&source, &body)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if source != p.SHA256 {
		return nil, errors.New("已提交的恢复步骤来源不同")
	}
	var result map[string]any
	if err = json.Unmarshal(body, &result); err != nil {
		return nil, err
	}
	result["replayed"] = true
	return result, nil
}

func (p *Plan) commitImport(tx *sql.Tx, result map[string]any, folder string) (any, error) {
	result["committed"] = true
	op := p.operation
	if op != nil {
		result["instance_id"], result["batch_id"], result["step_id"] = op.instance, op.batch, op.step
	}
	body, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return nil, err
	}
	if op != nil {
		if _, err = tx.Exec(`CREATE TABLE IF NOT EXISTS of_import_receipt (
   id INTEGER PRIMARY KEY, instance_id TEXT NOT NULL, batch_id TEXT NOT NULL,
   step_id TEXT NOT NULL, uid INTEGER NOT NULL, source_sha256 TEXT NOT NULL,
   status TEXT NOT NULL, receipt_json BLOB NOT NULL, created_at TEXT NOT NULL,
   UNIQUE(instance_id,batch_id,step_id,uid))`); err != nil {
			return nil, err
		}
		_, err = tx.Exec(`INSERT INTO of_import_receipt(instance_id,batch_id,step_id,uid,source_sha256,status,receipt_json,created_at)
   VALUES (?,?,?,?,?,'committed',?,?)`, op.instance, op.batch, op.step, p.UID, p.SHA256, body, time.Now().UTC().Format(time.RFC3339Nano))
		if err != nil {
			return nil, fmt.Errorf("保存导入事务回执: %w", err)
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	if err = os.WriteFile(filepath.Join(folder, "receipt.json"), body, 0600); err != nil {
		result["receipt_warning"] = "存档已提交，备份目录的回执文件未保存"
	}
	return result, nil
}
