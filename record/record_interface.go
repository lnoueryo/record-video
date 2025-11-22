package record

import "github.com/pion/webrtc/v4"

type IRecord interface {
	Start(t *webrtc.TrackRemote)
	Stop(t *webrtc.TrackRemote, stopTimestamp uint64)
}