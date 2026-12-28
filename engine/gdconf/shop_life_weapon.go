package gdconf

// Each key is an original shop, grid, pool, pool index and item. Availability,
// price and the per-player purchase limit are evaluated by the shop itself.
var fixedShopLifeWeapons = map[[5]uint32]int32{
	{15000, 28, 15028, 1, 1001000}:  19,
	{1000, 19, 1018, 1, 1006010}:    18,
	{1000, 20, 1019, 1, 1001006}:    4,
	{15000, 1, 15001, 1, 1006001}:   18,
	{15000, 2, 15005, 1, 1005001}:   8,
	{15000, 35, 15035, 1, 1007001}:  22,
	{19200, 5, 19205, 1, 1006002}:   18,
	{19200, 6, 19206, 1, 1006003}:   18,
	{20400, 5, 20405, 1, 1006005}:   18,
	{20400, 6, 20406, 1, 1006006}:   18,
	{20600, 6, 20605, 6, 1001003}:   4,
	{20600, 7, 20606, 7, 1002003}:   5,
	{20600, 8, 20607, 8, 1005005}:   8,
	{20600, 9, 20608, 9, 1004004}:   7,
	{20600, 10, 20609, 10, 1006009}: 18,
	{20600, 11, 20610, 11, 1003006}: 6,
	{20800, 2, 20801, 6, 1001002}:   4,
	{20800, 3, 20802, 7, 1003004}:   6,
	{900, 36, 935, 1, 1009003}:      21,
	{900, 37, 936, 1, 1009003}:      21,
	{900, 38, 937, 1, 1009001}:      21,
	{900, 39, 938, 1, 1009001}:      21,
	{900, 53, 952, 1, 1009005}:      21,
	{900, 54, 953, 1, 1009005}:      21,
	{900, 55, 954, 1, 1009006}:      21,
	{900, 56, 955, 1, 1009006}:      21,
	{900, 57, 956, 1, 1009007}:      21,
	{900, 58, 957, 1, 1009007}:      21,
	{900, 70, 969, 1, 1009016}:      21,
	{900, 71, 970, 1, 1009017}:      21,
	{900, 72, 971, 1, 1009018}:      21,
	{900, 73, 972, 1, 1009016}:      21,
	{20300, 3, 20302, 1, 1007003}:   22,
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
	// The stock Unarmed tool deliberately has no visible mesh. Keep that
	// exception local to its exact one-time coin offer, never to combat loot.
	if item == 1001000 && kind == 19 {
		return ok && evidence.WeaponID == item && evidence.Canonical && !evidence.NormalCombat &&
			!evidence.Eligible && evidence.Name && evidence.Description && evidence.Icon &&
			weapon.WeaponInfo.AssetFullName == "Model/Weapon/TypeLife/CollectionGloves/Weapon_CollectionGloves_00" &&
			!evidence.Model && len(evidence.Reasons) == 2 &&
			evidence.Reasons[0] == "normal_combat" && evidence.Reasons[1] == "model" &&
			slot.BuyMaxCount == 1 && slot.NewShopRefreshType == 0 && !product.IsRepeatedInBag &&
			len(product.ShopCurrencyItem) == 1 && product.ShopCurrencyItem[0] != nil &&
			product.ShopCurrencyItem[0].CurrencyID == 101 && product.ShopCurrencyItem[0].Price == 500 &&
			product.ShopCurrencyItem[0].IncreasingID == 0
	}
	return ok && evidence.WeaponID == item && evidence.Canonical && !evidence.NormalCombat && !evidence.Eligible &&
		evidence.Name && evidence.Description && evidence.Icon && evidence.Model &&
		len(evidence.Reasons) == 1 && evidence.Reasons[0] == "normal_combat"
}
