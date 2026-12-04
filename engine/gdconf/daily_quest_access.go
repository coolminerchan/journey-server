package gdconf

func GetDailyQuestCatalog() *DailyQuestCatalog {
	if cc == nil {
		return nil
	}
	return cc.DailyQuests
}
