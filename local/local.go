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
	// 🔹 コンテキスト付きコマンド
	ctx, cancel := context.WithCancel(context.Background())
	r.ctx = ctx
	r.cancel = cancel

	port, cmd, _, err := RunLocalFFmpeg(t.ID(), t.Codec().MimeType);if err != nil {
		fmt.Println("Error: ", err)
	}
	r.cmd = cmd

	// 別goroutineで監視
	go func() {
		<-ctx.Done()
		if r.cmd.Process != nil {
			// SIGTERMを送る（Windowsなら Kill()）
			fmt.Println("kill ffmpeg")
			r.cmd.Process.Signal(syscall.SIGTERM)
		}
	}()
	fmt.Println(port)
	// 実際の録画処理
		time.Sleep(3 * time.Second)
	go SendRTPToLocalFFmpeg(ctx, t, port)
}

func (r *Recorder) Stop(t *webrtc.TrackRemote) {
    fmt.Println("🟡 Stopping recording...")

    // 1️⃣ RTP送信を止める
    if r.cancel != nil {
        r.cancel() // SendRTP側で <-ctx.Done() 監視して止めるようにしておく
    }

    // 2️⃣ ffmpeg が「入力が来ない」と気づくまで待つ
    time.Sleep(2 * time.Second)

    // 3️⃣ q を送ってflush
    if r.cmd != nil {
        if stdin, err := r.cmd.StdinPipe(); err == nil {
            fmt.Println("🟡 Sending 'q' to ffmpeg stdin for graceful stop")
            stdin.Write([]byte("q\n"))
            stdin.Close()
        } else {
            fmt.Println("⚠️ Could not open ffmpeg stdin:", err)
        }

        // 4️⃣ Waitしてflushを完了させる
        done := make(chan struct{})
        go func() {
            r.cmd.Wait()
            close(done)
        }()

        select {
        case <-done:
            fmt.Println("✅ ffmpeg exited normally")
        case <-time.After(20 * time.Second):
            fmt.Println("⚠️ Timeout, forcing kill")
            r.cmd.Process.Kill()
        }
    }
}