package record

import "github.com/pion/webrtc/v4"

type IRecord interface {
	Start(video *webrtc.TrackRemote, audio *webrtc.TrackRemote)
	Stop(video *webrtc.TrackRemote, audio *webrtc.TrackRemote, stopClientTimestampMs uint64)
}