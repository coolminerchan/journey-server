package saveimport

import (
	"encoding/json"
	"errors"
	"flag"
	"io"
	"strings"
)

func Run(args []string, output io.Writer) error {
	if len(args) == 0 {
		return errors.New("请选择 preview 或 apply")
	}
	flags := flag.NewFlagSet("save-import", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	archive := flags.String("archive", "", "")
	database := flags.String("database", "", "")
	digest := flags.String("digest", "", "")
	replace := flags.Bool("replace", false, "")
	instance := flags.String("instance", "", "")
	mode := flags.String("mode", "", "")
	instanceID := flags.String("instance-id", "", "")
	batchID := flags.String("batch-id", "", "")
	step := flags.String("step-id", "", "")
	owner := flags.Uint64("owner", 0, "")
	uid := flags.Uint64("uid", 0, "")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if args[0] == "init" {
		value, err := InitializeDatabase(*database)
		if err != nil {
			return err
		}
		return json.NewEncoder(output).Encode(value)
	}
	if args[0] == "policy" {
		value, err := SetPolicy(*instance, *mode)
		if err != nil {
			return err
		}
		return json.NewEncoder(output).Encode(value)
	}
	if args[0] == "garden-list" {
		value, err := GardenLibraryList(*instance)
		if err != nil {
			return err
		}
		return json.NewEncoder(output).Encode(value)
	}
	if args[0] == "offline-options-preview" || args[0] == "offline-options-apply" {
		if *uid == 0 || *uid > uint64(^uint32(0)) {
			return errors.New("无效的单机存档 UID")
		}
		value, err := OfflineOptions(*database, *instance, uint32(*uid), *mode, *digest, args[0] == "offline-options-apply")
		if err != nil {
			return err
		}
		return json.NewEncoder(output).Encode(value)
	}
	if *archive == "" {
		return errors.New("请选择账号 ZIP")
	}
	if args[0] == "garden-preview" || args[0] == "garden-apply" || args[0] == "garden-store" {
		garden, err := ReadGardenArchive(*archive, *database)
		if err != nil {
			return err
		}
		var value any = garden
		if args[0] == "garden-store" {
			if *owner > uint64(^uint32(0)) {
				return errors.New("家园归属无效")
			}
			value, err = StoreGarden(garden, *database, *instance, *digest, uint32(*owner))
			if err != nil {
				return err
			}
		}
		if args[0] == "garden-apply" {
			if *owner > uint64(^uint32(0)) || *uid > uint64(^uint32(0)) {
				return errors.New("家园归属或目标 UID 无效")
			}
			value, err = ApplyGarden(garden, *database, *instance, *digest, uint32(*owner), uint32(*uid), *replace)
			if err != nil {
				return err
			}
		}
		return json.NewEncoder(output).Encode(value)
	}
	a, err := ReadArchive(*archive)
	if err != nil {
		if args[0] == "inspect" && strings.Contains(err.Error(), "备份缺少成功的原始角色主响应") {
			value, gardenError := ReadGardenArchive(*archive, *database)
			if gardenError != nil {
				return gardenError
			}
			return json.NewEncoder(output).Encode(value)
		}
		return err
	}
	plan, err := Convert(a)
	if err != nil {
		return err
	}
	var result any = plan
	plan.Kind = "account"
	if err = plan.bindOperation(*instance, *instanceID, *batchID, *step, args[0]); err != nil {
		return err
	}
	switch args[0] {
	case "preview", "inspect":
		if *database != "" {
			if err = plan.validateDailyTaskArchive(*database, *instance); err != nil {
				return err
			}
			result, err = Preview(plan, *database)
		}
	case "apply":
		result, err = Apply(plan, *database, *instance, *digest, *replace)
	case "social-apply":
		result, err = ApplySocial(plan, *database, *instance, *digest)
	case "world-apply":
		result, err = ApplyWorld(plan, *database, *instance, *digest)
	case "verify":
		result, err = VerifyDatabase(plan, *database)
	default:
		return errors.New("无效的账号恢复操作")
	}
	if err != nil {
		return err
	}
	return json.NewEncoder(output).Encode(result)
}
