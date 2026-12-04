package gdconf

// Each key is an original shop, grid, pool, pool index and item. Availability,
// price and the per-player purchase limit are evaluated by the shop itself.
var fixedShopLifeWeapons = map[[5]uint32]int32{
	{900, 36, 935, 1, 1009003}:    21,
	{900, 37, 936, 1, 1009003}:    21,
	{900, 38, 937, 1, 1009001}:    21,
	{900, 39, 938, 1, 1009001}:    21,
	{900, 53, 952, 1, 1009005}:    21,
	{900, 54, 953, 1, 1009005}:    21,
	{900, 55, 954, 1, 1009006}:    21,
	{900, 56, 955, 1, 1009006}:    21,
	{900, 57, 956, 1, 1009007}:    21,
	{900, 58, 957, 1, 1009007}:    21,
	{900, 70, 969, 1, 1009016}:    21,
	{900, 71, 970, 1, 1009017}:    21,
	{900, 72, 971, 1, 1009018}:    21,
	{900, 73, 972, 1, 1009016}:    21,
	{20300, 3, 20302, 1, 1007003}: 22,
}

func ShopLifeWeaponAllowed(shop, grid, pool, index, item uint32) bool {
	kind, bound := fixedShopLifeWeapons[[5]uint32{shop, grid, pool, index, item}]
	if !bound || cc == nil || cc.WeaponRewards == nil || cc.Excel == nil ||
		cc.Excel.Shop == nil || cc.Excel.Weapon == nil || cc.Excel.Item == nil {
		return false
	}
	slot := GetGrid(shop, grid)
	product := GetPools(pool)[index]
	if slot == nil || slot.ShopPoolID != int32(pool) || product == nil || product.ItemID != int32(item) ||
		product.ItemNum != 1 || product.AddItemID != 0 || product.AddItemNum != 0 {
		return false
	}
	weapon, goods := cc.Excel.Weapon.WeaponAllMap[item], cc.Excel.Item.ItemMap[item]
	if weapon == nil || weapon.WeaponInfo == nil || goods == nil || goods.NewBagItemTag != 2 ||
		weapon.WeaponInfo.ItemID != int32(item) || weapon.WeaponInfo.NewWeaponSystemType != 6 || weapon.WeaponInfo.NewWeaponType != kind {
		return false
	}
	group := weapon.PropertyGroup[1]
	if group == nil || group.MinLevel < 1 || group.MaxLevel < group.MinLevel {
		return false
	}
	evidence, ok := cc.WeaponRewards.Templates[item]
	return ok && evidence.WeaponID == item && evidence.Canonical && !evidence.NormalCombat && !evidence.Eligible &&
		evidence.Name && evidence.Description && evidence.Icon && evidence.Model &&
		len(evidence.Reasons) == 1 && evidence.Reasons[0] == "normal_combat"
}
