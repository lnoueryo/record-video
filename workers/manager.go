package workers

import (
	"archive/tar"
	"bytes"
	"context"
	"fmt"
	"io"
	"math/rand"
	"net"
	"os"
	"path/filepath"

	// "runtime"
	"text/template"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/client"
	"github.com/docker/go-connections/nat"
	"github.com/google/uuid"
	"github.com/pion/webrtc/v4"
)

const sdpTemplate = `v=0
o=- 0 0 IN IP4 127.0.0.1
s={{.Codec}} stream
c=IN IP4 0.0.0.0
t=0 0
m=video {{.Port}} RTP/AVP 96
a=rtpmap:96 {{.Codec}}/90000
a=recvonly
`

type SDPInfo struct {
	Codec string
	Port  int
}

// tarContext: Docker build コンテキストを TAR で作成
func tarContext(src string) (io.Reader, error) {
	pr, pw := io.Pipe()
	tw := tar.NewWriter(pw)
	go func() {
		defer pw.Close()
		defer tw.Close()
		filepath.Walk(src, func(file string, fi os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			header, _ := tar.FileInfoHeader(fi, file)
			relPath, _ := filepath.Rel(src, file)
			header.Name = relPath
			tw.WriteHeader(header)
			if fi.Mode().IsRegular() {
				f, _ := os.Open(file)
				defer f.Close()
				io.Copy(tw, f)
			}
			return nil
		})
	}()
	return pr, nil
}

// 🔹 コンテナ起動関数
func RunContainer(id string, trackCodec string) (string, int, error) {
	codec := normalizeCodec(trackCodec)
	ctx := context.Background()
	cli, _ := client.NewClientWithOpts(client.FromEnv, client.WithAPIVersionNegotiation())

	// 🔹 build ffmpeg image
	fmt.Println("build image")
	buildCtx, err := tarContext("./workers/ffmpeg")
	if err != nil {
		return "", 0, fmt.Errorf("failed to create build context: %w", err)
	}

	buildResp, err := cli.ImageBuild(ctx, buildCtx, types.ImageBuildOptions{
		Tags:       []string{"ffmpeg-worker:latest"},
		Remove:     true,
		Dockerfile: "Dockerfile",
	})
	if err != nil {
		return "", 0, fmt.Errorf("failed to build ffmpeg image: %w", err)
	}

	fmt.Println("✅ Building ffmpeg-worker image...")
	if _, err := io.Copy(os.Stdout, buildResp.Body); err != nil {
		return "", 0, fmt.Errorf("failed to read build response: %w", err)
	}
	defer buildResp.Body.Close()
	fmt.Println("io.Copy build image")
	io.Copy(os.Stdout, buildResp.Body)

	// 🔹 ランダムポートを生成
	rand.Seed(time.Now().UnixNano())
	port := rand.Intn(10000) + 50000

	// 🔹 SDP動的生成
	containerName := fmt.Sprintf("ffmpeg-worker-%s", id)

	// 🔹 コンテナ作成
	fmt.Println("create container")
	hostRoot := os.Getenv("HOST_PROJECT_PATH")
	if hostRoot == "" {
		fmt.Print("HOST_PROJECT_PATH not set")
		hostRoot, _ = os.Getwd()
	}

	outputDir := filepath.Join(hostRoot, "output")
	fmt.Println("🔹 Host Root:", hostRoot)
	fmt.Println("🔹 Mounting host path:", outputDir)
	containerPort := nat.Port(fmt.Sprintf("%d/udp", port))
	resp, err := cli.ContainerCreate(ctx,
		&container.Config{
			Image:        "ffmpeg-worker:latest",
			OpenStdin:    true,
			StdinOnce:    true,
			Tty:          false,
			ExposedPorts: nat.PortSet{containerPort: struct{}{}},
			Cmd: []string{
				"ffmpeg",
				"-loglevel", "debug",
				"-protocol_whitelist", "pipe,file,udp,rtp",
				"-fflags", "nobuffer+genpts",
				"-flags", "low_delay",
				"-use_wallclock_as_timestamps", "1",
				"-i", "-",
				"-r", "30",
				"-c:v", "libx264",
				"-preset", "ultrafast",
				"-tune", "zerolatency",
				"-movflags", "+faststart",
				"-f", "mp4", fmt.Sprintf("/output/%s.mp4", uuid.New().String()),
			},
			// Cmd: []string{
			// 	"ffmpeg",
			// 	"-loglevel", "debug",
			// 	"-protocol_whitelist", "pipe,file,udp,rtp",
			// 	// "-analyzeduration", "1000000",
			// 	// "-probesize", "1000000",
			// 	// "-fflags", "nobuffer",
			// 	"-flags", "low_delay",
			// 	"-i", "-", // stdin から SDP を受け取り
			// 	"-r", "60",
			// 	"-use_wallclock_as_timestamps", "1",
			// 	"-start_at_zero",
			// 	"-fflags", "+genpts",
			// 	"-c:v", "libx264",
			// 	"-preset", "ultrafast",
			// 	"-tune", "zerolatency",
			// 	"-movflags", "+faststart",
			// 	"-f", "mp4", fmt.Sprintf("/output/%s.mp4", uuid.New().String()),
			// },
		},
		&container.HostConfig{
			NetworkMode: "stream-net", // または "host", "stream-net"
			Binds: []string{
				fmt.Sprintf("%s:/output", outputDir),
			},
			PortBindings: nat.PortMap{
				containerPort: []nat.PortBinding{
					{
						HostIP:   "0.0.0.0",
						HostPort: fmt.Sprintf("%d", port),
					},
				},
			},
		},
		nil, nil, containerName,
	)
	if err != nil {
		return "", 0, err
	}

	// 🔹 コンテナを起動
	if err := cli.ContainerStart(ctx, resp.ID, container.StartOptions{}); err != nil {
		return "", 0, fmt.Errorf("failed to start container: %w", err)
	}

	// 🔹 Attach（stdinが開いた後に行う）
	hijack, err := cli.ContainerAttach(ctx, resp.ID, container.AttachOptions{
		Stream: true,
		Stdin:  true,
		Stdout: true,
		Stderr: true,
	})
	if err != nil {
		return "", 0, fmt.Errorf("failed to attach: %w", err)
	}
	defer hijack.Close()
	time.Sleep(6 * time.Second)
	sdpInfo := SDPInfo{Codec: codec, Port: port}
	var sdpBuf bytes.Buffer
	tmpl := template.Must(template.New("sdp").Parse(sdpTemplate))
	tmpl.Execute(&sdpBuf, sdpInfo)
	io.Copy(hijack.Conn, &sdpBuf)
	go io.Copy(os.Stdout, hijack.Reader)

	// 🔹 SDPを送信
	if hijack.Conn == nil {
		return "", 0, fmt.Errorf("attach returned nil connection")
	}

	fmt.Println("Writing SDP to container stdin...")
	if _, err := io.Copy(hijack.Conn, &sdpBuf); err != nil {
		return "", 0, fmt.Errorf("failed to write SDP: %w", err)
	}
	hijack.CloseWrite()

	fmt.Println("✅ Container started:", resp.ID)

	// 🔹 コンテナIPを取得
	var info types.ContainerJSON
	for {
		info, err = cli.ContainerInspect(ctx, resp.ID)
		if err != nil {
			return "", 0, err
		}
		if info.State.Running {
			fmt.Println("✅ Container is running")
			break
		}
		fmt.Println("⏳ Waiting for container to start...")
		time.Sleep(500 * time.Millisecond)
	}
	containerIP := ""
	for name, netSettings := range info.NetworkSettings.Networks {
		if name == "stream-net" { // 明示的にstream-netを選ぶ
			containerIP = netSettings.IPAddress
			break
		}
	}
	fmt.Printf("✅ %s running at %s:%d (%s)\n", containerName, containerIP, port, codec)

	return containerIP, port, nil
}

// 🔹 コンテナ停止関数
func StopContainer(id string) error {
	ctx := context.Background()
	cli, err := client.NewClientWithOpts(client.FromEnv, client.WithAPIVersionNegotiation())
	if err != nil {
		return err
	}

	containerName := fmt.Sprintf("ffmpeg-worker-%s", id)

	// コンテナ情報を取得
	containers, err := cli.ContainerList(ctx, container.ListOptions{All: true})
	if err != nil {
		return err
	}

	// 対象コンテナを検索
	var targetID string
	for _, c := range containers {
		for _, name := range c.Names {
			if name == "/"+containerName {
				targetID = c.ID
				break
			}
		}
	}

	if targetID == "" {
		return fmt.Errorf("container %s not found", containerName)
	}

	fmt.Printf("🟡 Stopping container %s...\n", containerName)
	if err := cli.ContainerStop(ctx, targetID, container.StopOptions{}); err != nil {
		return fmt.Errorf("failed to stop container: %v", err)
	}

	fmt.Printf("🧹 Removing container %s...\n", containerName)
	if err := cli.ContainerRemove(ctx, targetID, container.RemoveOptions{
		RemoveVolumes: true,
		Force:         true,
	}); err != nil {
		return fmt.Errorf("failed to remove container: %v", err)
	}

	fmt.Printf("✅ Container %s stopped and removed\n", containerName)
	return nil
}

// 🔹 UDP送信
func SendRTPToContainer(t *webrtc.TrackRemote, containerIp string, port int) error {
	addrStr := fmt.Sprintf("%s:%d", containerIp, port)
	udpAddr, err := net.ResolveUDPAddr("udp", addrStr)
	if err != nil {
		return fmt.Errorf("failed to resolve UDP addr %s: %w", addrStr, err)
	}
	conn, err := net.Dial("udp", addrStr)
	defer conn.Close()

	fmt.Printf("🎬 Start sending RTP packets to %s\n", udpAddr)
	fmt.Printf("🎬 Start sending RTP packets to %s\n", addrStr)
	// skipped := false
	// for {
	// 	pkt, _, err := t.ReadRTP()
	// 	if err != nil {
	// 		break
	// 	}
	// 	if !skipped {
	// 		if pkt.Marker { // keyframe markerを利用して検出
	// 			skipped = true
	// 		} else {
	// 			continue
	// 		}
	// 	}
	// 	// 以降のパケットを送信
	// 	raw, _ := pkt.Marshal()
	// 	conn.Write(raw)
	// }
	buf := make([]byte, 1500)
	for {
		n, _, readErr := t.Read(buf)
		if readErr != nil {
			fmt.Println("❌ Read error:", readErr)
		}
		_, writeErr := conn.Write(buf[:n])
		if writeErr != nil {
			fmt.Println("❌ UDP send error:", writeErr)
			break
		}
	}
	return nil
}
func SendRTP(t *webrtc.TrackRemote, port int) error {
	conn, err := net.Dial("udp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		panic(err)
	}
	defer conn.Close()

	// Create a track to fan out our incoming video to all peers
	buf := make([]byte, 1500)
	for {
		n, _, readErr := t.Read(buf)
		if readErr != nil {
			fmt.Println("❌ Read error:", readErr)
		}
		_, writeErr := conn.Write(buf[:n])

		if writeErr != nil {
			fmt.Println("❌ UDP send error:", writeErr)
			break
		}
	}
	return nil
}

func normalizeCodec(mime string) string {
	switch mime {
	case "video/VP8":
		return "VP8"
	case "video/VP9":
		return "VP9"
	case "video/H264":
		return "H264"
	case "audio/opus":
		return "OPUS"
	default:
		return "VP8" // fallback
	}
}

