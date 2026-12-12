package game

import pb "google.golang.org/protobuf/proto"

// Retain the object captured by a deferred sender, never copy MessageState.
func restoreReply(dst, src pb.Message) { pb.Reset(dst); pb.Merge(dst, src) }
