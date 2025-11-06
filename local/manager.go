package local

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"text/template"
	"time"

	"github.com/google/uuid"
	"github.com/pion/webrtc/v4"
)

type SDPInfo struct {
	Codec string
	Port  int
}

const sdpTemplate = `v=0
o=- 0 0 IN IP4 127.0.0.1
s={{.Codec}} stream
c=IN IP4 127.0.0.1
t=0 0
m=video {{.Port}} RTP/AVP 96
a=rtpmap:96 {{.Codec}}/90000
`

// 🔹 ffmpegをローカルで起動する
func RunLocalFFmpeg(id string, trackCodec string) (int, *exec.Cmd, io.WriteCloser, error) {
	codec := normalizeCodec(trackCodec)

	randPort := 50000 + (time.Now().Nanosecond() % 10000)

	outputDir := filepath.Join(".", "output")
	os.MkdirAll(outputDir, 0755)
	outputFile := filepath.Join(outputDir, fmt.Sprintf("%s.mp4", uuid.New().String()))

	cmd := exec.Command(
		"ffmpeg",
		"-loglevel", "info",
		"-protocol_whitelist", "file,pipe,udp,rtp,fd",
		"-fflags", "nobuffer+genpts",
		"-flags", "low_delay",
		"-use_wallclock_as_timestamps", "1",
		"-i", "-",
		"-r", "30",
		"-c:v", "libx264",
		"-preset", "ultrafast",
		"-tune", "zerolatency",
		"-movflags", "+faststart",
		"-f", "mp4", fmt.Sprintf("./output/%s.mp4", uuid.New().String()),
	)

	// 標準出力/エラーをターミナルへ
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return 0, nil, nil, err
	}

	fmt.Println("🎬 Starting ffmpeg process locally…")
	if err := cmd.Start(); err != nil {
		return 0, nil, nil, fmt.Errorf("failed to start ffmpeg: %w", err)
	}

	// SDP送信
	sdpInfo := SDPInfo{Codec: codec, Port: randPort}
	var sdpBuf bytes.Buffer
	tmpl := template.Must(template.New("sdp").Parse(sdpTemplate))
	tmpl.Execute(&sdpBuf, sdpInfo)

	fmt.Println("🟢 Sending SDP to ffmpeg stdin...")
	stdin.Write(sdpBuf.Bytes())
	stdin.Close()

	fmt.Printf("✅ ffmpeg started on port %d, saving to %s\n", randPort, outputFile)

	return randPort, cmd, stdin, nil
}

// 🔹 RTP送信
func SendRTPToLocalFFmpeg(ctx context.Context, t *webrtc.TrackRemote, port int) {
    addrStr := fmt.Sprintf("127.0.0.1:%d", port)
    conn, _ := net.Dial("udp", addrStr)
    defer conn.Close()

    fmt.Println("🎬 Sending RTP packets to", addrStr)
    buf := make([]byte, 1500)

    for {
        select {
        case <-ctx.Done():
            fmt.Println("🛑 Stopping RTP send")
            return
        default:
            n, _, err := t.Read(buf)
            if err != nil {
                fmt.Println("❌ Read error:", err)
                return
            }
            conn.Write(buf[:n])
        }
    }
}

func normalizeCodec(mime string) string {
	if mime == "video/VP8" || mime == "VP8" {
		return "VP8"
	}
	if mime == "video/H264" || mime == "H264" {
		return "H264"
	}
	return "VP8"
}