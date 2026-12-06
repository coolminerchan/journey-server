package game

import (
	"gucooing/lolo/protocol/proto"
	"testing"
	"time"
)

func TestStudioCrewConsentAndTransfer(t *testing.T) {
	now := time.Unix(1300000000, 0)
	room := &ChannelInfo{}
	do := func(uid uint32, q crewRequest) {
		t.Helper()
		if _, err := room.crewCommand(uid, &q, now); err != nil {
			t.Fatal(q.Action, err)
		}
	}
	reject := func(uid uint32, q crewRequest) {
		t.Helper()
		if _, err := room.crewCommand(uid, &q, now); err == nil {
			t.Fatal("accepted", q.Action)
		}
	}
	do(1, crewRequest{Action: "create", Text: "花园"})
	do(2, crewRequest{Action: "join", Target: 1})
	reject(3, crewRequest{Action: "countdown", Seconds: 3})
	do(1, crewRequest{Action: "slate", Text: "01/A"})
	do(1, crewRequest{Action: "retake"})
	do(1, crewRequest{Action: "place", Text: "A"})
	do(2, crewRequest{Action: "claim", Text: "A"})
	reject(1, crewRequest{Action: "claim", Text: "A"})
	do(2, crewRequest{Action: "ready"})
	do(1, crewRequest{Action: "countdown", Seconds: 5})
	do(1, crewRequest{Action: "cue", Text: "入场"})
	do(2, crewRequest{Action: "ack", ID: 1})
	team := room.crewOf(2)
	if team.Take != 2 || team.Start != now.UnixMilli()+5000 || team.Members[2].Ack != 1 {
		t.Fatal("slate")
	}
	obj := studioObject{data: studioProp{Item: 5040001, Key: 7}, info: &proto.FurnitureDetailsInfo{FurnitureId: 123}}
	room.studio = studioRoom{1: &studioSet{1, map[uint32]studioObject{7: obj}}, 2: &studioSet{2, map[uint32]studioObject{7: obj}}}
	do(1, crewRequest{Action: "invite", Target: 2, Keys: []uint32{7}})
	reject(2, crewRequest{Action: "accept", Target: 1, Revision: 1})
	do(2, crewRequest{Action: "lock", Target: 1})
	if room.crewLockError(1, nil, now.UnixMilli()) == nil || room.crewLockError(1, nil, now.Add(2*time.Minute).UnixMilli()) != nil {
		t.Fatal("lease")
	}
	reject(2, crewRequest{Action: "edit", Target: 1, Revision: 5})
	do(1, crewRequest{Action: "revoke"})
	reject(2, crewRequest{Action: "lock", Target: 1})
	do(1, crewRequest{Action: "offer", Target: 2, Keys: []uint32{7}})
	reject(3, crewRequest{Action: "accept", Target: 1, Revision: 1})
	do(2, crewRequest{Action: "accept", Target: 1, Revision: 1})
	if len(room.studio[1].objects) != 0 || len(room.studio[2].objects) != 2 {
		t.Fatal("transfer")
	}
	reject(2, crewRequest{Action: "accept", Target: 1, Revision: 1})
	room.exitCrew(1)
	if room.crewOf(2) != nil {
		t.Fatal("cleanup")
	}
}
