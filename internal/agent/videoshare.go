package agent

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"sync"

	"github.com/coder/websocket"
)

const (
	videoHeaderSize = 64 + 12
	videoPacketMax  = 32 << 20
	keyFlag         = uint64(1) << 62
	viewerQueue     = 128
)

var resetVideo = []byte{17}

// videoStreams runs one scrcpy video server per distinct stream settings and
// fans its packets out to every viewer with those settings (decision #221).
type videoStreams struct {
	s     *Scrcpy
	start func(ctx context.Context, opts string) (video, control net.Conn, err error)

	mu sync.Mutex
	m  map[videoOptions]*videoStream
}

type videoStream struct {
	streams *videoStreams
	opts    videoOptions
	cancel  context.CancelFunc
	ctrlMu  sync.Mutex

	mu      sync.Mutex
	control net.Conn
	header  []byte
	config  []byte
	viewers []*videoViewer
	ended   bool
}

type videoChunk struct {
	data   []byte
	header bool
	config bool
}

type videoViewer struct {
	stream  *videoStream
	out     chan videoChunk
	waitKey bool
	code    websocket.StatusCode
	reason  string
	uhid    map[uint16]uint16
}

func newVideoStreams(s *Scrcpy) *videoStreams {
	vs := &videoStreams{s: s, m: map[videoOptions]*videoStream{}}
	vs.start = func(ctx context.Context, opts string) (net.Conn, net.Conn, error) {
		conns, err := s.start(ctx, opts, 2)
		if err != nil {
			return nil, nil, err
		}
		return conns[0], conns[1], nil
	}
	return vs
}

// join adds a viewer to the stream with o's settings, starting it when none
// runs. A viewer of a running stream gets its header and latest config
// packet, then packets from the key frame the server is asked for.
func (vs *videoStreams) join(o videoOptions) *videoViewer {
	vs.mu.Lock()
	st := vs.m[o]
	if st == nil {
		ctx, cancel := context.WithCancel(context.Background())
		st = &videoStream{streams: vs, opts: o, cancel: cancel}
		vs.m[o] = st
		go st.run(ctx)
	}
	v := &videoViewer{stream: st, out: make(chan videoChunk, viewerQueue), waitKey: true}
	st.mu.Lock()
	st.viewers = append(st.viewers, v)
	late := st.header != nil
	if late {
		v.out <- videoChunk{data: st.header, header: true}
		if st.config != nil {
			v.out <- videoChunk{data: st.config, config: true}
		}
	}
	st.mu.Unlock()
	vs.mu.Unlock()
	if late {
		_ = st.write(resetVideo)
	}
	return v
}

// leave removes a viewer; the last one stops the server.
func (vs *videoStreams) leave(v *videoViewer) {
	st := v.stream
	vs.mu.Lock()
	defer vs.mu.Unlock()
	st.mu.Lock()
	defer st.mu.Unlock()
	for i, x := range st.viewers {
		if x == v {
			st.viewers = append(st.viewers[:i], st.viewers[i+1:]...)
			break
		}
	}
	if len(st.viewers) == 0 && !st.ended {
		st.ended = true
		if vs.m[st.opts] == st {
			delete(vs.m, st.opts)
		}
		st.cancel()
	}
}

const uhidInput = 13

// control passes a viewer's control message to the device.
func (v *videoViewer) control(msg []byte) error {
	if len(msg) >= 5 && msg[0] == uhidInput {
		if v.uhid == nil {
			v.uhid = map[uint16]uint16{}
		}
		v.uhid[binary.BigEndian.Uint16(msg[1:])] = binary.BigEndian.Uint16(msg[3:])
	}
	return v.stream.write(msg)
}

// releaseKeys sends an empty report for every UHID device the viewer used:
// the server, shared with other viewers, keeps its devices until it stops,
// and a key the viewer held would stay pressed (decision #221).
func (v *videoViewer) releaseKeys() {
	for id, size := range v.uhid {
		msg := make([]byte, 5+int(size))
		msg[0] = uhidInput
		binary.BigEndian.PutUint16(msg[1:], id)
		binary.BigEndian.PutUint16(msg[3:], size)
		_ = v.stream.write(msg)
	}
	v.uhid = nil
}

func (st *videoStream) write(msg []byte) error {
	st.mu.Lock()
	c := st.control
	st.mu.Unlock()
	if c == nil {
		return io.ErrClosedPipe
	}
	st.ctrlMu.Lock()
	defer st.ctrlMu.Unlock()
	_, err := c.Write(msg)
	return err
}

func (st *videoStream) run(ctx context.Context) {
	defer st.cancel()
	s := st.streams.s
	o := st.opts
	opts := videoOpts(o.codec, o.bitRate, o.maxFPS, o.maxSize, viewerKeyInterval) + " control=true clipboard_autosync=false"
	video, control, err := st.streams.start(ctx, opts)
	if err != nil {
		if ctx.Err() == nil {
			s.log.Warn("scrcpy start", "err", err)
		}
		st.end(websocket.StatusTryAgainLater, "screen is not available yet")
		return
	}
	go func() {
		<-ctx.Done()
		video.Close()
		control.Close()
	}()
	go func() {
		_, _ = io.Copy(io.Discard, control)
		st.cancel()
	}()
	st.mu.Lock()
	st.control = control
	st.mu.Unlock()

	tap := io.Discard
	if o.codec == "h264" {
		f := s.video.open()
		defer s.video.close(f)
		tap = &f.tap
	}
	err = st.read(video, tap)
	if ctx.Err() == nil {
		s.log.Debug("scrcpy video stream ended", "err", err)
	}
	st.end(websocket.StatusGoingAway, "stream ended")
}

func (st *videoStream) read(video io.Reader, tap io.Writer) error {
	header := make([]byte, videoHeaderSize)
	if _, err := io.ReadFull(video, header); err != nil {
		return err
	}
	st.mu.Lock()
	st.header = header
	for _, v := range st.viewers {
		v.offer(st, videoChunk{data: header, header: true}, false)
	}
	st.mu.Unlock()
	_, _ = tap.Write(header)
	for {
		head := make([]byte, 12)
		if _, err := io.ReadFull(video, head); err != nil {
			return err
		}
		size := binary.BigEndian.Uint32(head[8:])
		if size > videoPacketMax {
			return fmt.Errorf("video packet of %d bytes", size)
		}
		packet := make([]byte, 12+int(size))
		copy(packet, head)
		if _, err := io.ReadFull(video, packet[12:]); err != nil {
			return err
		}
		flags := binary.BigEndian.Uint64(head)
		config := flags&configFlag != 0
		st.mu.Lock()
		if config {
			st.config = packet
		}
		for _, v := range st.viewers {
			v.offer(st, videoChunk{data: packet, config: config}, !config && flags&keyFlag != 0)
		}
		st.mu.Unlock()
		_, _ = tap.Write(packet)
	}
}

// offer queues a chunk without blocking. A viewer that can't keep up loses
// what it has queued and resumes at the next key frame.
func (v *videoViewer) offer(st *videoStream, c videoChunk, key bool) {
	if key {
		v.waitKey = false
	}
	if v.waitKey && !c.header && !c.config {
		return
	}
	select {
	case v.out <- c:
		return
	default:
	}
	header := false
	for drained := false; !drained; {
		select {
		case x := <-v.out:
			header = header || x.header
		default:
			drained = true
		}
	}
	v.waitKey = true
	if header {
		v.out <- videoChunk{data: st.header, header: true}
	}
	if st.config != nil {
		v.out <- videoChunk{data: st.config, config: true}
	}
	if key {
		v.waitKey = false
		v.out <- c
	}
}

func (st *videoStream) end(code websocket.StatusCode, reason string) {
	vs := st.streams
	vs.mu.Lock()
	defer vs.mu.Unlock()
	st.mu.Lock()
	defer st.mu.Unlock()
	st.ended = true
	if vs.m[st.opts] == st {
		delete(vs.m, st.opts)
	}
	for _, v := range st.viewers {
		v.code, v.reason = code, reason
		close(v.out)
	}
	st.viewers = nil
}
