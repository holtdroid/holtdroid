package docker

import (
	"archive/tar"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/klauspost/compress/zstd"

	"github.com/holtdroid/holtdroid/contract"
)

const (
	probeFile        = "/probe"
	maxImportEntries = 1 << 22
	archiveRoot      = "/snapshot"
)

var errUnpackEnded = errors.New("docker stopped reading the archive")

type diskProbe struct {
	size, avail, total int64
}

// probe measures the filesystem holding vol and, with du, the bytes in it.
func (p *Provider) probe(ctx context.Context, device, vol string, du bool) (diskProbe, error) {
	size := "echo 0"
	if du {
		size = "du -sb /from | cut -f1"
	}
	script := "{ " + size + " && df -B1 --output=avail,size /from | tail -n 1; } > " + probeFile
	raw, err := p.runHelper(ctx, device, script, []Mount{readOnly(vol, "/from")}, probeFile)
	if err != nil {
		return diskProbe{}, fmt.Errorf("measure disk: %w", err)
	}
	f := strings.Fields(string(raw))
	var out diskProbe
	nums := []*int64{&out.size, &out.avail, &out.total}
	if len(f) != len(nums) {
		return out, fmt.Errorf("measure disk: unexpected output %q", raw)
	}
	for i, n := range nums {
		if *n, err = strconv.ParseInt(f[i], 10, 64); err != nil {
			return out, fmt.Errorf("measure disk: unexpected output %q", raw)
		}
	}
	return out, nil
}

// reserveSpace holds need bytes of the host's disk until release is called,
// so concurrent copies into different devices can't share one reserve.
func (p *Provider) reserveSpace(d diskProbe, need int64) (release func(), err error) {
	minFree, _, _ := p.cfg.Snapshots.parse()
	reserve := max(minFree, d.total/100*int64(p.cfg.Snapshots.MinFreePercent))
	p.devMu.Lock()
	defer p.devMu.Unlock()
	if left := d.avail - p.reserved - need; left < reserve {
		return nil, fmt.Errorf("%w: a snapshot of %d bytes would leave %d of %d bytes free on the Docker host, under the reserve of %d", contract.ErrNoSpace, need, max(left, 0), d.total, reserve)
	}
	p.reserved += need
	return func() {
		p.devMu.Lock()
		p.reserved -= need
		p.devMu.Unlock()
	}, nil
}

// readFile reads one regular file out of a container.
func (p *Provider) readFile(ctx context.Context, cid, file string) ([]byte, error) {
	rc, err := p.engine.CopyFromContainer(ctx, cid, file)
	if err != nil {
		return nil, fmt.Errorf("read %s from the helper: %w", file, err)
	}
	defer rc.Close()
	tr := tar.NewReader(rc)
	if _, err := tr.Next(); err != nil {
		return nil, fmt.Errorf("read %s from the helper: %w", file, err)
	}
	return io.ReadAll(io.LimitReader(tr, 64<<10))
}

func (p *Provider) ExportSnapshot(ctx context.Context, id, snapshot string) (io.ReadCloser, error) {
	l, err := p.lockDevice(id)
	if err != nil {
		return nil, err
	}
	r, err := p.deviceRecord(ctx, id)
	if err == nil {
		err = p.copyInFlight(ctx, id)
	}
	i := slices.IndexFunc(r.snapshots, func(s contract.Snapshot) bool { return s.ID == snapshot })
	if err == nil && i < 0 {
		err = fmt.Errorf("%w: snapshot %s of device %s", contract.ErrNotFound, snapshot, id)
	}
	if err != nil {
		p.unlockDevice(id, l)
		return nil, err
	}
	s, vol := r.snapshots[i], snapshotVolume(id, snapshot)
	p.beginCopy(l)
	done := func() {
		p.endCopy(l)
		p.unlockDevice(id, l)
	}
	rc, cid, err := p.openExport(ctx, id, vol, &s)
	if err != nil {
		done()
		return nil, fmt.Errorf("export snapshot %s of device %s: %w", snapshot, id, err)
	}
	pr, pw := io.Pipe()
	go func() {
		err := writeExport(pw, rc, s)
		_ = rc.Close()
		p.removeHelper(ctx, cid)
		done()
		_ = pw.CloseWithError(err)
	}()
	return pr, nil
}

func (p *Provider) openExport(ctx context.Context, device, vol string, s *contract.Snapshot) (io.ReadCloser, string, error) {
	if s.Size == 0 {
		pr, err := p.probe(ctx, device, vol, true)
		if err != nil {
			return nil, "", err
		}
		s.Size = pr.size
	}
	cid, err := p.createHelper(context.WithoutCancel(ctx), device, "true", []Mount{readOnly(vol, archiveRoot)})
	if err != nil {
		return nil, "", err
	}
	if _, err := p.readFile(ctx, cid, archiveRoot+"/"+snapshotMarker); err != nil {
		p.removeHelper(ctx, cid)
		return nil, "", fmt.Errorf("the snapshot is incomplete: %w", err)
	}
	rc, err := p.engine.CopyFromContainer(ctx, cid, archiveRoot)
	if err != nil {
		p.removeHelper(ctx, cid)
		return nil, "", err
	}
	return rc, cid, nil
}

// writeExport turns Docker's tar of /snapshot into a snapshot archive.
func writeExport(w io.Writer, docker io.Reader, s contract.Snapshot) error {
	zw, err := zstd.NewWriter(w)
	if err != nil {
		return err
	}
	tw := tar.NewWriter(zw)
	if err := contract.WriteSnapshotManifest(tw, contract.SnapshotManifest{Size: s.Size, Label: s.Label, CreatedAt: s.CreatedAt}, s.CreatedAt); err != nil {
		return err
	}
	base := path.Base(archiveRoot)
	rel := func(name string) string {
		name = strings.TrimPrefix(strings.TrimPrefix(name, "./"), base)
		return strings.TrimPrefix(name, "/")
	}
	tr := tar.NewReader(docker)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		name := rel(h.Name)
		if name == "" {
			name = "./"
		}
		if strings.TrimSuffix(name, "/") == snapshotMarker {
			continue
		}
		link := h.Linkname
		if h.Typeflag == tar.TypeLink {
			link = rel(link)
		}
		if err := tw.WriteHeader(cleanHeader(h, name, link)); err != nil {
			return err
		}
		if _, err := io.Copy(tw, tr); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return zw.Close()
}

// cleanHeader keeps what a restore needs: numeric owners, mode, times and
// links. Extended attributes and PAX records are dropped.
func cleanHeader(h *tar.Header, name, link string) *tar.Header {
	typ := h.Typeflag
	if typ == tar.TypeRegA { //nolint:staticcheck
		typ = tar.TypeReg
	}
	out := &tar.Header{Typeflag: typ, Name: name, Linkname: link, Mode: h.Mode, Uid: h.Uid, Gid: h.Gid, ModTime: h.ModTime}
	if typ == tar.TypeReg {
		out.Size = h.Size
	}
	return out
}

func (p *Provider) ImportSnapshot(ctx context.Context, id string, req contract.ImportSnapshot, archive io.Reader) (contract.Snapshot, error) {
	if err := contract.ValidDeviceID(id); err != nil {
		return contract.Snapshot{}, err
	}
	zr, err := zstd.NewReader(archive, zstd.WithDecoderMaxMemory(256<<20))
	if err != nil {
		return contract.Snapshot{}, err
	}
	defer zr.Close()
	tr := tar.NewReader(zr)
	m, err := contract.ReadSnapshotManifest(tr)
	if err != nil {
		return contract.Snapshot{}, err
	}
	if _, maxImport, _ := p.cfg.Snapshots.parse(); maxImport > 0 && m.Size > maxImport {
		return contract.Snapshot{}, fmt.Errorf("%w: the snapshot has %d bytes, more than the %d this provider imports", contract.ErrTooLarge, m.Size, maxImport)
	}
	l, err := p.lockDevice(id)
	if err != nil {
		return contract.Snapshot{}, err
	}
	defer p.unlockDevice(id, l)
	if _, err := p.deviceRecord(ctx, id); err != nil {
		return contract.Snapshot{}, err
	}
	if err := p.copyInFlight(ctx, id); err != nil {
		return contract.Snapshot{}, err
	}
	s := contract.Snapshot{ID: newSnapshotID(), Label: cmp.Or(req.Label, m.Label), Size: m.Size, CreatedAt: m.CreatedAt.UTC()}
	if s.CreatedAt.IsZero() {
		s.CreatedAt = p.now().UTC()
	}
	err = p.copyUnlocked(l, func() error {
		vol, err := p.createSnapshotVolume(ctx, id, s)
		if err != nil {
			return err
		}
		if err := p.importInto(ctx, id, vol, tr, m.Size); err != nil {
			p.removeVolume(ctx, vol)
			return err
		}
		return nil
	})
	if err != nil {
		return contract.Snapshot{}, fmt.Errorf("import a snapshot of device %s: %w", id, err)
	}
	return s, nil
}

func (p *Provider) importInto(ctx context.Context, device, vol string, tr *tar.Reader, size int64) error {
	pr, err := p.probe(ctx, device, vol, false)
	if err != nil {
		return err
	}
	release, err := p.reserveSpace(pr, size)
	if err != nil {
		return err
	}
	defer release()
	cid, err := p.createHelper(context.WithoutCancel(ctx), device, "true", []Mount{writable(vol, archiveRoot)})
	if err != nil {
		return err
	}
	defer p.removeHelper(ctx, cid)
	rd, wr := io.Pipe()
	var root *tar.Header
	checked := make(chan error, 1)
	go func() {
		var err error
		root, err = copyImport(wr, tr, size)
		_ = wr.CloseWithError(err)
		checked <- err
	}()
	err = p.engine.CopyToContainer(ctx, cid, archiveRoot, rd)
	_ = rd.CloseWithError(errUnpackEnded)
	if checkErr := <-checked; checkErr != nil && (err == nil || !errors.Is(checkErr, errUnpackEnded)) {
		return checkErr
	}
	if err != nil {
		return fmt.Errorf("unpack: %w", err)
	}
	script := markerScript(size)
	if root != nil {
		script = fmt.Sprintf("chown %d:%d /to && chmod %o /to && %s", root.Uid, root.Gid, root.Mode&0o7777, script)
	}
	_, err = p.runHelper(ctx, device, script, []Mount{writable(vol, "/to")}, "")
	return err
}

// copyImport checks an archive's entries after its manifest and writes them
// as a plain tar for Docker to unpack: no paths out of the snapshot, no
// device nodes or setuid files, no more bytes than the manifest declares.
// Docker skips the root directory, so its header is returned instead.
func copyImport(w io.Writer, tr *tar.Reader, size int64) (*tar.Header, error) {
	tw := tar.NewWriter(w)
	var root *tar.Header
	var total int64
	symlinks := map[string]bool{}
	for n := 0; ; n++ {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %w", contract.ErrInvalid, err)
		}
		if n >= maxImportEntries {
			return nil, fmt.Errorf("%w: more than %d entries", contract.ErrInvalid, maxImportEntries)
		}
		name, err := importName(h, symlinks)
		if err != nil {
			return nil, err
		}
		link := ""
		switch h.Typeflag {
		case tar.TypeReg, tar.TypeRegA: //nolint:staticcheck
			if total += h.Size; total > size {
				return nil, fmt.Errorf("%w: the archive holds more than the %d bytes its manifest declares", contract.ErrInvalid, size)
			}
		case tar.TypeDir:
		case tar.TypeSymlink:
			link = h.Linkname
			if link == "" || (!path.IsAbs(link) && escapes(path.Join(path.Dir(name), link))) {
				return nil, fmt.Errorf("%w: symlink %s points out of the snapshot", contract.ErrInvalid, h.Name)
			}
			symlinks[name] = true
		case tar.TypeLink:
			link = path.Clean(h.Linkname)
			if path.IsAbs(link) || escapes(link) || link == "." || hasSymlinkParent(link, symlinks) {
				return nil, fmt.Errorf("%w: hard link %s points out of the snapshot", contract.ErrInvalid, h.Name)
			}
			if symlinks[link] {
				symlinks[name] = true
			}
		default:
			return nil, fmt.Errorf("%w: %s is neither a file, a directory nor a link", contract.ErrInvalid, h.Name)
		}
		if h.Mode&0o4000 != 0 || (h.Mode&0o2000 != 0 && h.Typeflag != tar.TypeDir) {
			return nil, fmt.Errorf("%w: %s is setuid or setgid", contract.ErrInvalid, h.Name)
		}
		if name == "./" {
			root = cleanHeader(h, name, link)
			continue
		}
		if err := tw.WriteHeader(cleanHeader(h, name, link)); err != nil {
			return nil, err
		}
		if _, err := io.Copy(tw, tr); err != nil {
			return nil, fmt.Errorf("%w: %w", contract.ErrInvalid, err)
		}
	}
	return root, tw.Close()
}

func importName(h *tar.Header, symlinks map[string]bool) (string, error) {
	if path.IsAbs(h.Name) || strings.ContainsRune(h.Name, 0) {
		return "", fmt.Errorf("%w: absolute path %s", contract.ErrInvalid, h.Name)
	}
	name := path.Clean(h.Name)
	switch {
	case name == ".":
		if h.Typeflag != tar.TypeDir {
			return "", fmt.Errorf("%w: the root of a snapshot is a directory", contract.ErrInvalid)
		}
		return "./", nil
	case escapes(name):
		return "", fmt.Errorf("%w: path %s leaves the snapshot", contract.ErrInvalid, h.Name)
	case name == snapshotMarker:
		return "", fmt.Errorf("%w: %s appears twice", contract.ErrInvalid, snapshotMarker)
	case hasSymlinkParent(name, symlinks):
		return "", fmt.Errorf("%w: path %s goes through a symlink", contract.ErrInvalid, h.Name)
	}
	return name, nil
}

func escapes(clean string) bool {
	clean = path.Clean(clean)
	return clean == ".." || strings.HasPrefix(clean, "../")
}

func hasSymlinkParent(name string, symlinks map[string]bool) bool {
	for dir := path.Dir(name); dir != "." && dir != "/"; dir = path.Dir(dir) {
		if symlinks[dir] {
			return true
		}
	}
	return false
}
