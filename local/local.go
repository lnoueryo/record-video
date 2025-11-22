package local

import (
	"context"
	"fmt"
	"live/record"
	"os/exec"

	"github.com/pion/webrtc/v4"
)

type Recorder struct {
	ctx              context.Context
	cancel           context.CancelFunc
	cmd              *exec.Cmd
	stopAtRtpTS      uint32
	startRtpTS       uint32
}

func NewRecorder() record.IRecord {
	return &Recorder{}
}

func (r *Recorder) Start(t *webrtc.TrackRemote) {

    // ★★★ 最重要：状態リセット ★★★
    r.startRtpTS = 0
    r.stopAtRtpTS = 0

    ctx, cancel := context.WithCancel(context.Background())
    r.ctx = ctx
    r.cancel = cancel

    port, cmd, _, err := RunLocalFFmpeg(t)
    if err != nil {
        fmt.Println("Error:", err)
        return
    }

    r.cmd = cmd
    fmt.Println("FFmpeg port:", port)

    go SendRTPToLocalFFmpeg(ctx, t, port, r)
}

func (r *Recorder) Stop(t *webrtc.TrackRemote, stopClientTimestampMs uint64) {
	// ★ JS の timestamp(μs) → ms に変換済みで来る前提
	// ★ ms を 90kHz の RTP timestamp に変換
	stopRtp := uint32(stopClientTimestampMs * 90)

	// ★ 基準を startRtpTS に合わせる
	r.stopAtRtpTS = r.startRtpTS + stopRtp

	fmt.Printf("🟡 Calculated stopAtRtpTS = %d (start=%d + %d)\n",
		r.stopAtRtpTS, r.startRtpTS, stopRtp)
}