package local

import (
	"context"
	"fmt"
	"live/record"
	"os/exec"
	"syscall"
	"time"

	"github.com/pion/webrtc/v4"
)

type Recorder struct {
	ctx    context.Context
	cancel context.CancelFunc
	cmd    *exec.Cmd
}

func NewRecorder() record.IRecord {
	return &Recorder{}
}

func (r *Recorder) Start(t *webrtc.TrackRemote) {
	ctx, cancel := context.WithCancel(context.Background())
	r.ctx = ctx
	r.cancel = cancel

	port, cmd, _, err := RunLocalFFmpeg(t)
	if err != nil {
		fmt.Println("Error: ", err)
		return
	}

	r.cmd = cmd

	go func() {
		<-ctx.Done()
		if r.cmd != nil && r.cmd.Process != nil {
            time.Sleep(4 * time.Second)
			fmt.Println("kill ffmpeg")
			r.cmd.Process.Signal(syscall.SIGTERM)
		}
	}()
	fmt.Println("FFmpeg port:", port)

	go SendRTPToLocalFFmpeg(ctx, t, port)
}

func (r *Recorder) Stop(t *webrtc.TrackRemote) {
	fmt.Println("🟡 Stopping recording...")
	if r.cancel != nil {
		r.cancel()
	}

	// graceful stop
	if r.cmd != nil {
		if stdin, err := r.cmd.StdinPipe(); err == nil {
			fmt.Println("🟡 Sending 'q' to ffmpeg stdin for graceful stop")
			stdin.Write([]byte("q\n"))
			stdin.Close()
		}

		done := make(chan struct{})
		go func() {
			r.cmd.Wait()
			close(done)
		}()

		select {
		case <-done:
			fmt.Println("✅ ffmpeg exited normally")
		case <-time.After(10 * time.Second):
			fmt.Println("⚠️ Timeout, forcing kill")
			r.cmd.Process.Kill()
		}
	}
}