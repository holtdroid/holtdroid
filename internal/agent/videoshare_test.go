package agent

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/holtdroid/holtdroid/internal/contract"
	"github.com/holtdroid/holtdroid/internal/recording"
)

func videoHeader(codec string) []byte {
	h := make([]byte, videoHeaderSize)
	copy(h, "fake device")
	copy(h[64:], codec)
	binary.BigEndian.PutUint32(h[68:], 720)
	binary.BigEndian.PutUint32(h[72:], 1280)
	return h
}

func videoPacket(flags uint64, payload string) []byte {
	p := make([]byte, 12+len(payload))
	binary.BigEndian.PutUint64(p, flags)
	binary.BigEndian.PutUint32(p[8:], uint32(len(payload)))
	copy(p[12:], payload)
	return p
}

func configPacket(payload string) []byte { return videoPacket(configFlag, payload) }

func keyPacket(pts uint64, payload string) []byte { return videoPacket(keyFlag|pts, payload) }

func framePacket(pts uint64, payload string) []byte { return videoPacket(pts, payload) }

// pipeServer is the device end of one shared stream's sockets.
type pipeServer struct {
	opts  string
	video net.Conn
	ctx   context.Context

	mu      sync.Mutex
	control bytes.Buffer
}

func (p *pipeServer) send(t *testing.T, packets ...[]byte) {
	t.Helper()
	for _, b := range packets {
		if _, err := p.video.Write(b); err != nil {
			t.Fatalf("write to the stream: %v", err)
		}
	}
}

func (p *pipeServer) controlBytes() []byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	return bytes.Clone(p.control.Bytes())
}

type pipeStreams struct {
	s       *Scrcpy
	servers chan *pipeServer
	fail    error
}

func newPipeStreams(t *testing.T) *pipeStreams {
	t.Helper()
	p := &pipeStreams{servers: make(chan *pipeServer, 8)}
	p.s = NewScrcpy(DefaultScrcpyConfig(), nil, slog.New(slog.DiscardHandler))
	p.s.streams.start = func(ctx context.Context, opts string) (net.Conn, net.Conn, error) {
		if p.fail != nil {
			return nil, nil, p.fail
		}
		video, devVideo := net.Pipe()
		control, devControl := net.Pipe()
		srv := &pipeServer{opts: opts, video: devVideo, ctx: ctx}
		go func() {
			buf := make([]byte, 256)
			for {
				n, err := devControl.Read(buf)
				srv.mu.Lock()
				srv.control.Write(buf[:n])
				srv.mu.Unlock()
				if err != nil {
					return
				}
			}
		}()
		t.Cleanup(func() {
			devVideo.Close()
			devControl.Close()
		})
		p.servers <- srv
		return video, control, nil
	}
	return p
}

func (p *pipeStreams) server(t *testing.T) *pipeServer {
	t.Helper()
	select {
	case srv := <-p.servers:
		return srv
	case <-time.After(5 * time.Second):
		t.Fatal("no server started")
		return nil
	}
}

func (p *pipeStreams) noServer(t *testing.T) {
	t.Helper()
	select {
	case srv := <-p.servers:
		t.Fatalf("an extra server started: %s", srv.opts)
	case <-time.After(100 * time.Millisecond):
	}
}

func next(t *testing.T, v *videoViewer) []byte {
	t.Helper()
	select {
	case c, ok := <-v.out:
		if !ok {
			t.Fatalf("the stream ended: %d %s", v.code, v.reason)
		}
		return c.data
	case <-time.After(5 * time.Second):
		t.Fatal("no chunk")
		return nil
	}
}

func expect(t *testing.T, v *videoViewer, want ...[]byte) {
	t.Helper()
	for i, w := range want {
		if got := next(t, v); !bytes.Equal(got, w) {
			t.Fatalf("chunk %d = %x, want %x", i, got, w)
		}
	}
}

func ended(t *testing.T, v *videoViewer) {
	t.Helper()
	for {
		select {
		case _, ok := <-v.out:
			if !ok {
				return
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the viewer was not closed")
		}
	}
}

var (
	h264Opts = videoOptions{codec: "h264", maxFPS: 60, bitRate: 4_000_000}
	h265Opts = videoOptions{codec: "h265", maxFPS: 60, bitRate: 4_000_000}
)

func TestVideoStreamsShareServers(t *testing.T) {
	tests := []struct {
		name    string
		viewers []videoOptions
		servers int
	}{
		{"same settings share one", []videoOptions{h264Opts, h264Opts, h264Opts}, 1},
		{"other codec gets its own", []videoOptions{h264Opts, h265Opts}, 2},
		{"other size gets its own", []videoOptions{h264Opts, {codec: "h264", maxSize: 1280, maxFPS: 60, bitRate: 4_000_000}}, 2},
		{"other frame rate and bit rate get their own", []videoOptions{h264Opts, {codec: "h264", maxFPS: 30, bitRate: 4_000_000}, {codec: "h264", maxFPS: 60, bitRate: 1_000_000}}, 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newPipeStreams(t)
			for _, o := range tt.viewers {
				v := p.s.streams.join(o)
				defer p.s.streams.leave(v)
			}
			for range tt.servers {
				srv := p.server(t)
				if !strings.Contains(srv.opts, "control=true") {
					t.Errorf("a shared server runs without control: %s", srv.opts)
				}
			}
			p.noServer(t)
		})
	}
}

func TestVideoStreamsLateJoiner(t *testing.T) {
	p := newPipeStreams(t)
	a := p.s.streams.join(h264Opts)
	defer p.s.streams.leave(a)
	srv := p.server(t)
	head, c1, k1, f1 := videoHeader("h264"), configPacket("C1"), keyPacket(1, "K1"), framePacket(2, "F1")
	srv.send(t, head, c1, k1, f1)
	expect(t, a, head, c1, k1, f1)

	b := p.s.streams.join(h264Opts)
	defer p.s.streams.leave(b)
	waitFor(t, func() bool { return bytes.Equal(srv.controlBytes(), resetVideo) })
	f2, c2, k2, f3 := framePacket(3, "F2"), configPacket("C2"), keyPacket(4, "K2"), framePacket(5, "F3")
	srv.send(t, f2, c2, k2, f3)
	expect(t, a, f2, c2, k2, f3)
	expect(t, b, head, c1, c2, k2, f3)
	p.noServer(t)
}

func TestVideoStreamsSlowViewer(t *testing.T) {
	p := newPipeStreams(t)
	fast := p.s.streams.join(h264Opts)
	defer p.s.streams.leave(fast)
	slow := p.s.streams.join(h264Opts)
	defer p.s.streams.leave(slow)
	srv := p.server(t)

	head, config := videoHeader("h264"), configPacket("C")
	srv.send(t, head, config)
	expect(t, fast, head, config)
	var last []byte
	for i := range uint64(3 * viewerQueue) {
		last = framePacket(i+1, fmt.Sprint("F", i))
		if i%50 == 0 {
			last = keyPacket(i+1, fmt.Sprint("K", i))
		}
		srv.send(t, last)
		expect(t, fast, last)
	}

	expect(t, slow, head, config)
	c := next(t, slow)
	if c[0]&0x40 == 0 {
		t.Fatalf("the slow viewer resumed at %x, not at a key frame", c)
	}
	pts := func(p []byte) uint64 { return binary.BigEndian.Uint64(p) & (keyFlag - 1) }
	for len(slow.out) > 0 {
		prev := c
		if c = next(t, slow); pts(c) != pts(prev)+1 {
			t.Fatalf("%x follows %x after the resume", c, prev)
		}
	}
	if !bytes.Equal(c, last) {
		t.Fatalf("the slow viewer ends at %x, want %x", c, last)
	}
}

func TestVideoStreamsControl(t *testing.T) {
	p := newPipeStreams(t)
	a := p.s.streams.join(h264Opts)
	defer p.s.streams.leave(a)
	b := p.s.streams.join(h264Opts)
	defer p.s.streams.leave(b)
	srv := p.server(t)
	waitFor(t, func() bool { return a.control([]byte{0}) == nil })

	var wg sync.WaitGroup
	for i, v := range []*videoViewer{a, b} {
		wg.Go(func() {
			for range 100 {
				_ = v.control([]byte{2, byte(i), byte(i), byte(i)})
			}
		})
	}
	wg.Wait()
	want := 1 + 200*4
	waitFor(t, func() bool { return len(srv.controlBytes()) == want })
	msgs := srv.controlBytes()[1:]
	for i := 0; i < len(msgs); i += 4 {
		m := msgs[i : i+4]
		if m[0] != 2 || m[1] != m[2] || m[2] != m[3] {
			t.Fatalf("interleaved control messages at %d: %x", i, m)
		}
	}
}

func TestVideoStreamsLifecycle(t *testing.T) {
	tests := []struct {
		name   string
		end    func(t *testing.T, p *pipeStreams, srv *pipeServer, viewers []*videoViewer)
		code   websocket.StatusCode
		reason string
	}{
		{
			name: "last viewer leaving stops the server",
			end: func(t *testing.T, p *pipeStreams, srv *pipeServer, viewers []*videoViewer) {
				p.s.streams.leave(viewers[0])
				if srv.ctx.Err() != nil {
					t.Fatal("the server stopped with a viewer left")
				}
				p.s.streams.leave(viewers[1])
				<-srv.ctx.Done()
				_ = srv.video.SetReadDeadline(time.Now().Add(5 * time.Second))
				if _, err := srv.video.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
					t.Fatalf("the video socket is still open: %v", err)
				}
			},
		},
		{
			name: "stream end closes every viewer",
			end: func(t *testing.T, p *pipeStreams, srv *pipeServer, viewers []*videoViewer) {
				srv.video.Close()
				for _, v := range viewers {
					ended(t, v)
				}
			},
			code: websocket.StatusGoingAway, reason: "stream ended",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newPipeStreams(t)
			viewers := []*videoViewer{p.s.streams.join(h264Opts), p.s.streams.join(h264Opts)}
			srv := p.server(t)
			srv.send(t, videoHeader("h264"))
			tt.end(t, p, srv, viewers)
			for _, v := range viewers {
				if v.code != tt.code || v.reason != tt.reason {
					t.Errorf("closed with %d %q, want %d %q", v.code, v.reason, tt.code, tt.reason)
				}
			}
			waitFor(t, func() bool {
				p.s.streams.mu.Lock()
				defer p.s.streams.mu.Unlock()
				return len(p.s.streams.m) == 0
			})
			v := p.s.streams.join(h264Opts)
			defer p.s.streams.leave(v)
			p.server(t)
		})
	}
}

func TestVideoStreamsStartFailure(t *testing.T) {
	p := newPipeStreams(t)
	p.fail = errors.New("no device")
	v := p.s.streams.join(h264Opts)
	defer p.s.streams.leave(v)
	ended(t, v)
	if v.code != websocket.StatusTryAgainLater {
		t.Fatalf("closed with %d %q", v.code, v.reason)
	}
}

func TestVideoStreamsFeedRecordingOnce(t *testing.T) {
	tests := []struct {
		name  string
		opts  videoOptions
		feeds int
	}{
		{"h264 viewers share one feed", h264Opts, 1},
		{"other codecs feed nothing", h265Opts, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newPipeStreams(t)
			a := p.s.streams.join(tt.opts)
			defer p.s.streams.leave(a)
			b := p.s.streams.join(tt.opts)
			defer p.s.streams.leave(b)
			srv := p.server(t)
			srv.send(t, videoHeader(tt.opts.codec), configPacket("C"), keyPacket(1, "K"))
			expect(t, a, videoHeader(tt.opts.codec), configPacket("C"), keyPacket(1, "K"))
			h := p.s.video
			waitFor(t, func() bool {
				h.mu.Lock()
				defer h.mu.Unlock()
				return len(h.feeds) == tt.feeds && (tt.feeds == 0 || string(h.feeds[0].config) == "C")
			})
		})
	}
}

func TestVideoStreamsKeepTheRecordingsFeed(t *testing.T) {
	tests := []struct {
		name string
		run  func(t *testing.T, p *pipeStreams, srv *pipeServer, a *videoViewer)
		own  bool
	}{
		{
			name: "viewers coming and going keep the feed",
			run: func(t *testing.T, p *pipeStreams, srv *pipeServer, a *videoViewer) {
				b := p.s.streams.join(h264Opts)
				defer p.s.streams.leave(b)
				waitFor(t, func() bool { return bytes.Equal(srv.controlBytes(), resetVideo) })
				p.s.streams.leave(a)
				srv.send(t, keyPacket(2, "K2"))
				expect(t, b, videoHeader("h264"), configPacket("C"), keyPacket(2, "K2"))
			},
		},
		{
			name: "the last viewer leaving starts the recording's own stream",
			run: func(t *testing.T, p *pipeStreams, srv *pipeServer, a *videoViewer) {
				p.s.streams.leave(a)
			},
			own: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newPipeStreams(t)
			dev := newFakeScrcpy(t)
			p.s.dev = dev
			_, target := newUploads(t)
			rec := recording.Start(target, recording.DefaultConfig(), slog.New(slog.DiscardHandler))
			defer rec.Stop(context.Background())
			h := p.s.video
			h.attach(t.Context(), rec, &contract.RecordingStream{MaxSize: 720, MaxFPS: 10})
			defer h.detach(rec)
			runs := func() int {
				dev.mu.Lock()
				defer dev.mu.Unlock()
				return len(dev.cmds)
			}
			waitFor(t, func() bool { return runs() == 1 })
			want := fmt.Sprintf("video_bit_rate=%d max_fps=10 max_size=720 ", p.s.cfg.Record.BitRate)
			if cmd := dev.lastCmd(); !strings.Contains(cmd, "control=false") || !strings.Contains(cmd, want) {
				t.Fatalf("the recording's own stream: %q, want %q", cmd, want)
			}

			a := p.s.streams.join(h264Opts)
			srv := p.server(t)
			srv.send(t, videoHeader("h264"), configPacket("C"), keyPacket(1, "K"))
			expect(t, a, videoHeader("h264"), configPacket("C"), keyPacket(1, "K"))
			var feed *videoFeed
			waitFor(t, func() bool {
				h.mu.Lock()
				defer h.mu.Unlock()
				feed = h.active
				return len(h.feeds) == 1 && h.active == h.feeds[0] && h.own == nil
			})

			tt.run(t, p, srv, a)
			waitFor(t, func() bool {
				h.mu.Lock()
				defer h.mu.Unlock()
				if tt.own {
					return len(h.feeds) == 0 && h.own != nil
				}
				return h.active == feed && h.own == nil
			})
			if tt.own {
				waitFor(t, func() bool { return runs() == 2 })
			}
		})
	}
}

func TestScrcpyViewersShareServer(t *testing.T) {
	dev := newFakeScrcpy(t)
	base := scrcpyServer(t, dev)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	rw := dialWS(ctx, t, base+"/display/scrcpy")
	if _, msg, err := rw.Read(ctx); err != nil || !bytes.Equal(msg, videoHeader("h264")) {
		t.Fatalf("first viewer %x, %v", msg, err)
	}
	ro := dialWS(ctx, t, base+"/display/scrcpy?readonly=1")
	if _, msg, err := ro.Read(ctx); err != nil || !bytes.Equal(msg, videoHeader("h264")) {
		t.Fatalf("readonly viewer %x, %v", msg, err)
	}
	controlIs := func(want ...byte) func() bool {
		return func() bool {
			dev.mu.Lock()
			defer dev.mu.Unlock()
			return bytes.Equal(dev.control.Bytes(), want)
		}
	}
	waitFor(t, controlIs(17))
	for _, m := range [][]byte{{2, 9, 9}, resetVideo} {
		if err := ro.Write(ctx, websocket.MessageBinary, m); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, controlIs(17, 17))

	keyDown := []byte{13, 0, 1, 0, 8, 0, 0, 4, 0, 0, 0, 0, 0}
	if err := rw.Write(ctx, websocket.MessageBinary, keyDown); err != nil {
		t.Fatal(err)
	}
	waitFor(t, controlIs(append([]byte{17, 17}, keyDown...)...))
	_ = rw.Close(websocket.StatusNormalClosure, "")
	keyUp := []byte{13, 0, 1, 0, 8, 0, 0, 0, 0, 0, 0, 0, 0}
	waitFor(t, controlIs(append(append([]byte{17, 17}, keyDown...), keyUp...)...))

	dev.mu.Lock()
	defer dev.mu.Unlock()
	if len(dev.pushes) != 1 {
		t.Errorf("%d servers started for two viewers", len(dev.pushes))
	}
}
