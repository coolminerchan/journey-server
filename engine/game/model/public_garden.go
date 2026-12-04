package model

import "gucooing/lolo/protocol/proto"

// Public room storage IDs are not account owners, even if a later account ID
// numerically collides. Never load a private home or grant owner edit rights.
func PublicSceneGardenData(scene uint32) *SceneGardenData {
	return &SceneGardenData{ReadOnly: true, SceneId: scene, GardenFurnitureInfoMap: map[int64]*FurnitureDetailsInfo{}, OtherPlayerFurnitureInfoMap: map[uint32]*FurnitureDetailsInfo{}, PlacedCharacterMap: []*proto.ScenePlacedCharacter{}}
}
