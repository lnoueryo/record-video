package workers

import (
	"fmt"
	"live/record"

	"github.com/pion/webrtc/v4"
)

type Recorder struct {}

func NewRecorder() record.IRecord {
	return &Recorder{}
}

func (r *Recorder) Start(t *webrtc.TrackRemote) {
	ip, port, err := RunContainer(t.ID(), t.Codec().MimeType);if err != nil {
		fmt.Println(err)
		return
	}

	// IP不要！Docker内部DNSが名前解決してくれる
	// containerName := fmt.Sprintf("ffmpeg-worker-%s", id)
	go SendRTPToContainer(t, ip, port)
}
func (r *Recorder) Stop(t *webrtc.TrackRemote, stopTimestamp uint64) {
	err := StopContainer(t.ID());if err != nil {
		fmt.Println("❌ stop container error:", err)
	}
}