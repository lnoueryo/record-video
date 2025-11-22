package local

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math/rand"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"text/template"
	"time"

	"github.com/google/uuid"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
)

const sdpTemplate = `v=0
o=- 0 0 IN IP4 127.0.0.1
s=WebRTC Stream
c=IN IP4 127.0.0.1
t=0 0

m=video {{.VideoPort}} RTP/AVP 96
a=rtpmap:96 {{.VideoCodec}}/90000

m=audio {{.AudioPort}} RTP/AVP 111
a=rtpmap:111 opus/48000/2
`

type sdpInfo struct {
	Codec string
	Port  int
}

func normalizeCodec(codec string) string {
	if codec == "video/VP8" {
		return "VP8"
	}
	if codec == "video/H264" {
		return "H264"
	}
	return "VP8"
}

func RunLocalFFmpeg(video *webrtc.TrackRemote, audio *webrtc.TrackRemote) (int, int, *exec.Cmd, io.WriteCloser, error) {

    rand.Seed(time.Now().UnixNano())
    videoPort := 50000 + rand.Intn(5000)
    audioPort := 55000 + rand.Intn(5000)

    videoCodec := normalizeCodec(video.Codec().MimeType)

    out := filepath.Join("output", uuid.New().String()+".webm")
    os.MkdirAll("output", 0755)

    // ★あなたが指定したコマンドをそのまま使う
    cmd := exec.Command(
        "ffmpeg",
        "-protocol_whitelist", "file,pipe,udp,rtp,fd",
        "-i", "-",       // SDP 入力
        "-c:v", "libvpx",
        "-c:a", "copy",
        out,
    )

    cmd.Stdout = os.Stdout
    cmd.Stderr = os.Stderr

    stdin, err := cmd.StdinPipe()
    if err != nil {
        return 0, 0, nil, nil, err
    }

    if err := cmd.Start(); err != nil {
        return 0, 0, nil, nil, err
    }

    // ★ 2ポート用 SDP を書く
    sdpData := struct {
        VideoPort  int
        AudioPort  int
        VideoCodec string
    }{
        VideoPort:  videoPort,
        AudioPort:  audioPort,
        VideoCodec: videoCodec,
    }

    var buf bytes.Buffer
    tmpl := template.Must(template.New("sdp").Parse(sdpTemplate))
    tmpl.Execute(&buf, sdpData)

    stdin.Write(buf.Bytes())
    stdin.Close()

    return videoPort, audioPort, cmd, stdin, nil
}

func SendRTPToLocalFFmpeg(ctx context.Context, t *webrtc.TrackRemote, port int, r *Recorder) {
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	conn, _ := net.Dial("udp", addr)
	defer conn.Close()

	buf := make([]byte, 1500)

	for {
		select {
		case <-ctx.Done():
			fmt.Println("🛑 RTP sending stopped (context canceled)")
			return

		default:
			n, _, err := t.Read(buf)
			if err != nil {
				fmt.Println("RTP read error:", err)
				return
			}

			var pkt rtp.Packet
			if err := pkt.Unmarshal(buf[:n]); err == nil {

				// ★ 最初のパケットの timestamp を基準値にする
				if r.startRtpTS == 0 {
					r.startRtpTS = pkt.Timestamp
					fmt.Println("▶ Set startRtpTS =", r.startRtpTS)
				}

				rtpTS := pkt.Timestamp

				if r.stopAtRtpTS > 0 {
					fmt.Printf("rtpTS=%d  stopAt=%d\n", rtpTS, r.stopAtRtpTS)
				}

				// ---- ★ 停止ポイント到達 ----
				if r.stopAtRtpTS > 0 && rtpTS >= r.stopAtRtpTS {
					fmt.Printf("🟥 Stop point reached. rtpTS=%d >= %d\n",
						rtpTS, r.stopAtRtpTS)

					if r.cancel != nil {
						r.cancel()
					}
					return
				}
			}

			conn.Write(buf[:n])
		}
	}
}