package contract

import (
	"archive/tar"
	"encoding/json"
	"fmt"
	"io"
	"time"
)

// An exported snapshot is a tar compressed with zstd whose first entry is
// the manifest, a JSON SnapshotManifest named SnapshotManifestName; the
// snapshot's files follow, relative to the root of its /data.
const (
	SnapshotManifestName   = ".holtdroid-snapshot"
	SnapshotArchiveVersion = 1
	SnapshotArchiveType    = "application/zstd"
	maxManifestSize        = 64 << 10
)

type SnapshotManifest struct {
	Version   int       `json:"version"`
	Size      int64     `json:"size" doc:"bytes of the snapshot's files, uncompressed"`
	Label     string    `json:"label,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

type ImportSnapshot struct {
	Label string `json:"label,omitempty" doc:"the new snapshot's label; empty keeps the archive's"`
}

func WriteSnapshotManifest(tw *tar.Writer, m SnapshotManifest, mtime time.Time) error {
	m.Version = SnapshotArchiveVersion
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if err := tw.WriteHeader(&tar.Header{Name: SnapshotManifestName, Typeflag: tar.TypeReg, Mode: 0o600, Size: int64(len(raw)), ModTime: mtime, Format: tar.FormatPAX}); err != nil {
		return err
	}
	_, err = tw.Write(raw)
	return err
}

// ReadSnapshotManifest reads the archive's first entry, which must be the
// manifest of a version this build understands.
func ReadSnapshotManifest(tr *tar.Reader) (SnapshotManifest, error) {
	var m SnapshotManifest
	h, err := tr.Next()
	if err != nil {
		return m, fmt.Errorf("%w: not a snapshot archive: %w", ErrInvalid, err)
	}
	if h.Name != SnapshotManifestName || h.Typeflag != tar.TypeReg || h.Size > maxManifestSize {
		return m, fmt.Errorf("%w: a snapshot archive starts with %s", ErrInvalid, SnapshotManifestName)
	}
	if err := json.NewDecoder(io.LimitReader(tr, maxManifestSize)).Decode(&m); err != nil {
		return m, fmt.Errorf("%w: snapshot manifest: %w", ErrInvalid, err)
	}
	if m.Version != SnapshotArchiveVersion {
		return m, fmt.Errorf("%w: snapshot archive version %d, want %d", ErrInvalid, m.Version, SnapshotArchiveVersion)
	}
	if m.Size <= 0 {
		return m, fmt.Errorf("%w: snapshot manifest without a size", ErrInvalid)
	}
	return m, nil
}
