package agent

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/holtdroid/holtdroid/internal/contract"
)

// KeepAudio captures the device's audio for the whole session instead of
// per viewer, so the device never plays it out loud (phones).
// Record is the stream a recording runs while nobody watches in H.264.
type ScrcpyConfig struct {
	Server    string
	Version   string
	BitRate   int
	MaxFPS    int
	KeepAudio bool
	Record    RecordStream
}

type RecordStream struct {
	BitRate int
	MaxFPS  int
	MaxSize int
}

func (r RecordStream) with(s *contract.RecordingStream) RecordStream {
	if s == nil {
		return r
	}
	return RecordStream{BitRate: cmp.Or(s.BitRate, r.BitRate), MaxFPS: cmp.Or(s.MaxFPS, r.MaxFPS), MaxSize: cmp.Or(s.MaxSize, r.MaxSize)}
}

func DefaultScrcpyConfig() ScrcpyConfig {
	return ScrcpyConfig{
		Server: "/opt/scrcpy/scrcpy-server", Version: "3.3.3", BitRate: 4_000_000, MaxFPS: 30,
		Record: RecordStream{BitRate: 1_000_000, MaxFPS: 15, MaxSize: 1024},
	}
}

var videoCodecs = []string{"h264", "h265", "av1"}

// ScrcpyDevice is what the screen bridge needs from adb.
type ScrcpyDevice interface {
	Push(ctx context.Context, local, remote string) error
	ForwardTo(ctx context.Context, remote string) (int, error)
	RemoveForward(ctx context.Context, port int) error
	Run(ctx context.Context, cmd string) error
	Shell(ctx context.Context, cmd string) (string, error)
}

// Scrcpy runs scrcpy servers on the device. WebSockets on /display/scrcpy
// with the same stream settings share one server: device→browser messages
// carry the video socket's bytes (device and codec meta, then packets with
// frame meta); browser→device messages are control messages, written to the
// shared control socket as is. Every /display/audio WebSocket gets its own
// audio-only server.
type Scrcpy struct {
	cfg ScrcpyConfig
	dev ScrcpyDevice
	log *slog.Logger

	audio    *audioHub
	video    *videoHub
	streams  *videoStreams
	sound    *soundHub
	mu       sync.Mutex
	encoders []string
	submix   bool
	sdk      int
}

func NewScrcpy(cfg ScrcpyConfig, dev ScrcpyDevice, log *slog.Logger) *Scrcpy {
	s := &Scrcpy{cfg: cfg, dev: dev, log: log}
	s.video = newVideoHub(s)
	s.streams = newVideoStreams(s)
	s.sound = newSoundHub(s, cfg.KeepAudio)
	if cfg.KeepAudio {
		s.audio = newAudioHub(s)
	}
	return s
}

func (s *Scrcpy) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /display/scrcpy", s.serveVideo)
	if s.audio != nil {
		mux.HandleFunc("GET /display/audio", s.audio.serve)
	} else {
		mux.HandleFunc("GET /display/audio", s.serveAudio)
	}
}

// Run keeps the session's audio capture going when KeepAudio is set.
func (s *Scrcpy) Run(ctx context.Context) {
	if s.audio != nil {
		s.audio.run(ctx)
	}
}

type videoOptions struct {
	codec   string
	maxSize int
	maxFPS  int
	bitRate int
}

func (s *Scrcpy) videoOptions(q url.Values) (videoOptions, error) {
	o := videoOptions{codec: "h264", maxFPS: s.cfg.MaxFPS, bitRate: s.cfg.BitRate}
	if c := q.Get("codec"); c != "" {
		if !slices.Contains(videoCodecs, c) {
			return o, fmt.Errorf("unknown codec %q", c)
		}
		o.codec = c
	}
	for _, p := range []struct {
		name     string
		dst      *int
		min, max int
		zero     bool
	}{
		{"maxSize", &o.maxSize, 240, 4096, true},
		{"maxFps", &o.maxFPS, 1, 60, false},
		{"bitRate", &o.bitRate, 100_000, 50_000_000, false},
	} {
		v := q.Get(p.name)
		if v == "" {
			continue
		}
		n, err := strconv.Atoi(v)
		if err != nil || (n < p.min || n > p.max) && (n != 0 || !p.zero) {
			return o, fmt.Errorf("%s must be between %d and %d", p.name, p.min, p.max)
		}
		*p.dst = n
	}
	return o, nil
}

func (s *Scrcpy) serveVideo(w http.ResponseWriter, r *http.Request) {
	o, err := s.videoOptions(r.URL.Query())
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	ws, ctx, cancel, ok := accept(w, r)
	if !ok {
		return
	}
	defer cancel()
	defer func() { _ = ws.CloseNow() }()
	if o.codec != "h264" {
		if found, err := s.supports(ctx, o.codec); err == nil && !found {
			_ = ws.Close(contract.DisplayUnsupportedCodec, "this device has no "+o.codec+" encoder")
			return
		}
	}
	ro := r.URL.Query().Get("readonly") == "1"
	v := s.streams.join(o)
	defer s.streams.leave(v)
	go func() {
		defer cancel()
		defer v.releaseKeys()
		for {
			typ, data, err := ws.Read(ctx)
			if err != nil {
				return
			}
			if typ != websocket.MessageBinary {
				continue
			}
			if ro {
				if bytes.Equal(data, resetVideo) {
					_ = v.control(data)
				}
				continue
			}
			if v.control(data) == nil {
				s.video.control(data)
			}
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case c, ok := <-v.out:
			if !ok {
				_ = ws.Close(v.code, v.reason)
				return
			}
			if err := ws.Write(ctx, websocket.MessageBinary, c.data); err != nil {
				return
			}
		}
	}
}

// Key frames every few seconds keep recording segments short: software
// encoders (redroid's) otherwise send one only every minute or more.
const (
	viewerKeyInterval = 2
	recordKeyInterval = 1
)

// frame-rate replaces the 60 fps scrcpy declares to the encoder, which
// budgets bitRate per frame from it: at 30 fps the stream got half its bitrate.
func videoOpts(codec string, bitRate, maxFPS, maxSize, keyInterval int) string {
	opts := fmt.Sprintf("audio=false video_codec=%s video_bit_rate=%d max_fps=%d max_size=%d video_codec_options=i-frame-interval:int=%d",
		codec, bitRate, maxFPS, maxSize, keyInterval)
	if maxFPS > 0 {
		opts += fmt.Sprintf(",frame-rate:int=%d", maxFPS)
	}
	return opts
}

func (s *Scrcpy) serveAudio(w http.ResponseWriter, r *http.Request) {
	ws, ctx, cancel, ok := accept(w, r)
	if !ok {
		return
	}
	defer cancel()
	defer func() { _ = ws.CloseNow() }()
	// a recording's own capture stops before the viewer's starts: two at once
	// could leave one of them deaf
	f := s.sound.open()
	defer s.sound.close(f)
	conns, err := s.start(ctx, s.audioOpts(ctx, ""), 1)
	if err != nil {
		s.log.Warn("scrcpy audio start", "err", err)
		_ = ws.Close(websocket.StatusTryAgainLater, "audio is not available yet")
		return
	}
	bridge(ctx, cancel, ws, io.TeeReader(conns[0], &f.tap), conns[0], nil, nil)
}

func accept(w http.ResponseWriter, r *http.Request) (*websocket.Conn, context.Context, context.CancelFunc, bool) {
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return nil, nil, nil, false
	}
	ws.SetReadLimit(1 << 20)
	ctx, cancel := context.WithCancel(r.Context())
	return ws, ctx, cancel, true
}

// bridge copies stream (read from conn) to the WebSocket and the
// WebSocket's binary messages to control; without a control socket they are
// dropped.
func bridge(ctx context.Context, cancel context.CancelFunc, ws *websocket.Conn, stream io.Reader, conn, control net.Conn, onControl func([]byte)) {
	go func() {
		<-ctx.Done()
		conn.Close()
		if control != nil {
			control.Close()
		}
	}()
	if control != nil {
		go func() {
			_, _ = io.Copy(io.Discard, control)
			cancel()
		}()
	}
	go func() {
		defer cancel()
		for {
			typ, data, err := ws.Read(ctx)
			if err != nil {
				return
			}
			if typ != websocket.MessageBinary || control == nil {
				continue
			}
			if _, err := control.Write(data); err != nil {
				return
			}
			if onControl != nil {
				onControl(data)
			}
		}
	}()
	buf := make([]byte, 256<<10)
	for {
		n, err := stream.Read(buf)
		if n > 0 {
			if werr := ws.Write(ctx, websocket.MessageBinary, buf[:n]); werr != nil {
				return
			}
		}
		if err != nil {
			if ctx.Err() == nil {
				_ = ws.Close(websocket.StatusGoingAway, "stream ended")
			}
			return
		}
	}
}

// audioOpts starts an audio-only server. Android 11 lists an Opus encoder
// that fails to initialize, so it gets AAC.
func (s *Scrcpy) audioOpts(ctx context.Context, extra string) string {
	codec := "opus"
	if sdk := s.sdkVersion(ctx); sdk > 0 && sdk <= 30 {
		codec = "aac"
	}
	return strings.TrimSpace("video=false audio=true control=false audio_codec=" + codec + " send_device_meta=false " + extra)
}

func (s *Scrcpy) sdkVersion(ctx context.Context) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sdk == 0 {
		out, err := s.dev.Shell(ctx, "getprop ro.build.version.sdk")
		if err != nil {
			return 0
		}
		s.sdk, _ = strconv.Atoi(strings.TrimSpace(out))
	}
	return s.sdk
}

var encoderRe = regexp.MustCompile(`--video-codec=(\w+)`)

// supports reports whether the device has an encoder for codec. The list is
// read once from the server.
func (s *Scrcpy) supports(ctx context.Context, codec string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.encoders == nil {
		jar := "/data/local/tmp/holtdroid-scrcpy-list.jar"
		if err := s.dev.Push(ctx, s.cfg.Server, jar); err != nil {
			return false, err
		}
		out, err := s.dev.Shell(ctx, s.command(jar, "log_level=info list_encoders=true")+"; rm -f "+jar)
		if err != nil {
			return false, err
		}
		encoders := []string{}
		for _, m := range encoderRe.FindAllStringSubmatch(out, -1) {
			encoders = append(encoders, m[1])
		}
		s.encoders = encoders
	}
	return slices.Contains(s.encoders, codec), nil
}

// start runs a scrcpy server with opts until ctx ends and connects its
// sockets, in scrcpy's order: video, audio, control. Every run pushes its own
// jar and deletes it once the server has loaded it or failed (decision #218).
func (s *Scrcpy) start(ctx context.Context, opts string, sockets int) ([]net.Conn, error) {
	scid := fmt.Sprintf("%08x", rand.Int32())
	jar := "/data/local/tmp/holtdroid-scrcpy-" + scid + ".jar"
	if err := s.dev.Push(ctx, s.cfg.Server, jar); err != nil {
		s.removeJar(ctx, jar)
		return nil, fmt.Errorf("push scrcpy server: %w", err)
	}
	port, err := s.dev.ForwardTo(ctx, "localabstract:scrcpy_"+scid)
	if err != nil {
		s.removeJar(ctx, jar)
		return nil, err
	}
	go func() {
		<-ctx.Done()
		_ = s.dev.RemoveForward(context.WithoutCancel(ctx), port)
	}()

	exited := make(chan error, 1)
	cmd := s.command(jar, "scid="+scid+" log_level=warn tunnel_forward=true cleanup=false "+opts)
	go func() { exited <- s.dev.Run(ctx, cmd) }()

	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	deadline := time.Now().Add(15 * time.Second)
	var first net.Conn
	for {
		first, err = dialScrcpy(ctx, addr)
		if err == nil {
			break
		}
		select {
		case err := <-exited:
			s.removeJar(ctx, jar)
			return nil, fmt.Errorf("scrcpy server exited: %w", errors.Join(err, errors.New("no connection")))
		case <-ctx.Done():
			s.removeJar(ctx, jar)
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			s.removeJar(ctx, jar)
			return nil, fmt.Errorf("scrcpy server did not accept a connection: %w", err)
		}
	}
	go s.removeJar(ctx, jar)
	conns := []net.Conn{first}
	var d net.Dialer
	for len(conns) < sockets {
		c, err := d.DialContext(ctx, "tcp", addr)
		if err != nil {
			for _, c := range conns {
				c.Close()
			}
			return nil, err
		}
		conns = append(conns, c)
	}
	if strings.Contains(opts, "audio=true") {
		go s.giveSubmixVolume(ctx)
	}
	return conns, nil
}

func (s *Scrcpy) removeJar(ctx context.Context, jar string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if _, err := s.dev.Shell(ctx, "rm -f "+jar); err != nil {
		s.log.Debug("remove the scrcpy server", "jar", jar, "err", err)
	}
}

// submixVolume runs while a capture routes the media stream to
// remote_submix: Android has no volume step for that device yet, takes 0 and
// mutes the stream, so the capture is silent. It copies the speaker's step,
// once; a step set later (muting in the portal) stays.
const submixVolume = `for i in $(seq 40); do
m=$(dumpsys audio | grep -A8 -- '- STREAM_MUSIC:')
case "$m" in *'(remote_submix)'*) echo kept; exit;; esac
case "$m" in *'Devices: remote_submix'*)
  v=$(settings get system volume_music); case "$v" in ''|null) v=5;; esac
  cmd media_session volume --stream 3 --set "$v" >/dev/null; echo set; exit;;
esac
sleep 0.25
done`

func (s *Scrcpy) giveSubmixVolume(ctx context.Context) {
	s.mu.Lock()
	done := s.submix
	s.mu.Unlock()
	if done {
		return
	}
	out, err := s.dev.Shell(ctx, submixVolume)
	if err != nil {
		if ctx.Err() == nil {
			s.log.Warn("give the capture a volume", "err", err)
		}
		return
	}
	if strings.TrimSpace(out) != "" {
		s.mu.Lock()
		s.submix = true
		s.mu.Unlock()
	}
}

// dialScrcpy connects the first socket. adb accepts a forwarded connection
// even before the server listens and then closes it, so the connection only
// counts once the server's dummy byte arrives.
func dialScrcpy(ctx context.Context, addr string) (net.Conn, error) {
	var d net.Dialer
	c, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := io.ReadFull(c, make([]byte, 1)); err != nil {
		c.Close()
		return nil, err
	}
	_ = c.SetReadDeadline(time.Time{})
	return c, nil
}

// command starts the server as the shell user even when adbd runs as root:
// the clipboard service rejects root calling as com.android.shell and clears
// the clipboard instead.
// ashmemShim is holtdroid-redroid's ashmem on memfd for Android 16; adb shell
// children don't inherit it, and without it Codec2 encoders get no buffers.
const ashmemShim = "/system/lib64/libholtdroid_ashmem.so"

func (s *Scrcpy) command(jar, opts string) string {
	return fmt.Sprintf(`u=; [ "$(id -u)" = 0 ] && u="su 2000"; $u sh -c '[ -e %[1]s ] && export LD_PRELOAD=%[1]s; CLASSPATH=%[2]s app_process / com.genymobile.scrcpy.Server %[3]s %[4]s'`,
		ashmemShim, jar, s.cfg.Version, opts)
}
