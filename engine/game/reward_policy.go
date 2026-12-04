package game

import "gucooing/lolo/pkg/log"

func reportRewardFailure(context string, err error) {
	log.Game.Warnf("Gameplay reward refused (%s): %v", context, err)
}
