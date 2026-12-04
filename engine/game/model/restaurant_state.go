package model

type RestaurantOrder struct{ Food, Remaining uint32 }
type RestaurantState struct {
	Stage         uint32
	Day           string
	Board         map[uint32]uint32
	Orders        []RestaurantOrder
	Completed     map[uint32]bool
	Claimed       map[uint32]bool
	DailyClaims   map[uint32]bool
	LastClear     string
	SpecialWeight uint32
}
