package gdconf

import "fmt"

// StringWorldLevel.Text[1] specifies map-chest equipment caps. It specifies
// neither a minimum level nor an official random distribution. The local
// fallback uses the highest configured property band up to this cap.
func WorldEquipmentLevelCap(world, playerLevel uint32) (uint32, error) {
	switch world {
	case 0:
		return 39, nil
	case 1:
		return 49, nil
	case 2:
		return 59, nil
	case 3:
		if playerLevel < 39 {
			return 69, nil
		}
		return 79, nil
	case 4:
		if playerLevel < 42 {
			return 79, nil
		}
		return 89, nil
	case 5:
		return 100, nil
	default:
		return 0, fmt.Errorf("world equipment cap undefined for world %d", world)
	}
}
