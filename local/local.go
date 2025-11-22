package local

import (
	"context"
	"fmt"
	"live/record"
	"os/exec"

	"github.com/pion/webrtc/v4"
)

type Recorder struct {
	ctx        context.Context
	cancel     context.CancelFunc
	cmd        *exec.Cmd
	startRtpTS uint32
	stopAtRtpTS uint32
}

func NewRecorder() record.IRecord {
	return &Recorder{}
}

//
// -------------- START (video + audio 同時) --------------
//
func (r *Recorder) Start(video *webrtc.TrackRemote, audio *webrtc.TrackRemote) {

	// 🔄 状態リセット
	r.startRtpTS = 0
	r.stopAtRtpTS = 0

	ctx, cancel := context.WithCancel(context.Background())
	r.ctx = ctx
	r.cancel = cancel

	// FFmpeg 起動（video + audio 用 SDP）
	portVideo, portAudio, cmd, _, err := RunLocalFFmpeg(video, audio)
	if err != nil {
		fmt.Println("FFmpeg 起動エラー:", err)
		return
	}
	r.cmd = cmd

	fmt.Println("FFmpeg started. videoPort =", portVideo, "audioPort =", portAudio)

	// 🎥 映像
	if video != nil {
		go SendRTPToLocalFFmpeg(ctx, video, portVideo, r)
	}
	// 🔊 音声
	if audio != nil {
		go SendRTPToLocalFFmpeg(ctx, audio, portAudio, r)
	}
}

//
// -------------- STOP (video/audio の両方で終了) --------------
//
func (r *Recorder) Stop(video *webrtc.TrackRemote, audio *webrtc.TrackRemote, stopClientTimestampMs uint64) {

	// clientTimestamp(ms) → RTP timestamp(90kHz)
	stopRtp := uint32(stopClientTimestampMs * 90)

	// 映像トラックの最初の RTP TS を基準にする
	r.stopAtRtpTS = r.startRtpTS + stopRtp

	fmt.Printf("🟡 StopAtRtpTS = %d (start=%d + %d)\n",
		r.stopAtRtpTS, r.startRtpTS, stopRtp)

	// ⚠ ここでは cancel() を呼ばない
	// SendRTP の内部で stopAtRtpTS になったら自動で止まる
}