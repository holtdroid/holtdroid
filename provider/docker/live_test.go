//go:build dockerlive

package docker_test

import (
	"bytes"
	"context"
	"io"
	"os"
	"testing"

	"github.com/holtdroid/holtdroid/contract"
	"github.com/holtdroid/holtdroid/provider/docker"
	"github.com/holtdroid/holtdroid/secrets"
)

type noSecrets struct{}

func (noSecrets) Resolve(context.Context, secrets.Ref) (string, error) { return "", nil }

// TestLiveSnapshots runs against a real Docker Engine:
// HOLTDROID_DOCKER_HOST=unix://… go test -tags dockerlive -run Live ./provider/docker/
func TestLiveSnapshots(t *testing.T) {
	host := os.Getenv("HOLTDROID_DOCKER_HOST")
	if host == "" {
		t.Skip("HOLTDROID_DOCKER_HOST is not set")
	}
	const image = "ubuntu:24.04"
	eng, err := docker.NewClient(host)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if err := eng.PullImage(ctx, image); err != nil {
		t.Fatal(err)
	}
	cfg := docker.DefaultConfig()
	cfg.Image, cfg.Network = image, "bridge"
	p, err := docker.New(ctx, cfg, eng, noSecrets{})
	if err != nil {
		t.Fatal(err)
	}
	const id = "live-snapshot-test"
	t.Cleanup(func() { _ = p.DeleteDevice(context.Background(), id) })
	if _, err := p.PutDevice(ctx, id, contract.DeviceSpec{Owner: "test"}); err != nil {
		t.Fatal(err)
	}
	run := func(script string) {
		t.Helper()
		cid, err := eng.CreateContainer(ctx, "", docker.ContainerCreate{
			Image: image, Entrypoint: []string{"/bin/sh", "-c"}, Cmd: []string{script},
			HostConfig: docker.HostConfig{Mounts: []docker.Mount{{Type: "volume", Source: "holtdroid-device-" + id, Target: "/data"}}},
		})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = eng.RemoveContainer(context.Background(), cid, true, false) }()
		if err := eng.StartContainer(ctx, cid); err != nil {
			t.Fatal(err)
		}
		if code, err := eng.WaitContainer(ctx, cid); err != nil || code != 0 {
			t.Fatalf("%q exited %d, %v", script, code, err)
		}
	}

	run("chown 1000:1000 /data && chmod 771 /data && mkdir -p /data/app && chmod 2771 /data/app && echo v1 > /data/app/db && chown 10123:10123 /data/app/db && chmod 600 /data/app/db && ln /data/app/db /data/app/hard && ln -s app/db /data/link && ln -s /data/app/lib /data/app/abs && setfattr -n user.k -v x /data/app/db 2>/dev/null; true")
	s, err := p.CreateSnapshot(ctx, id, contract.CreateSnapshot{Label: "first"})
	if err != nil || s.Size <= 0 {
		t.Fatalf("snapshot %+v, %v", s, err)
	}
	rc, err := p.ExportSnapshot(ctx, id, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil {
		t.Fatal(err)
	}
	imported, err := p.ImportSnapshot(ctx, id, contract.ImportSnapshot{Label: "imported"}, bytes.NewReader(archive))
	if err != nil || imported.Size != s.Size {
		t.Fatalf("import %+v, %v", imported, err)
	}
	run("rm -rf /data/app /data/link && chown 0:0 /data && chmod 755 /data")
	if _, err := p.RestoreSnapshot(ctx, id, imported.ID); err != nil {
		t.Fatal(err)
	}
	run(`test "$(cat /data/app/db)" = v1 && test ! -e /data/.holtdroid-snapshot && test "$(stat -c %u:%g:%a /data/app/db)" = 10123:10123:600 && test "$(stat -c %u:%g:%a /data)" = 1000:1000:771 && test "$(stat -c %a /data/app)" = 2771 && test "$(stat -c %i /data/app/db)" = "$(stat -c %i /data/app/hard)" && test "$(readlink /data/link)" = app/db && test "$(readlink /data/app/abs)" = /data/app/lib`)
	if err := p.DeleteSnapshot(ctx, id, imported.ID); err != nil {
		t.Fatal(err)
	}
	run("echo v2 > /data/app/db && touch /data/extra")
	d, err := p.RestoreSnapshot(ctx, id, s.ID)
	if err != nil || len(d.Snapshots) != 1 || d.Snapshots[0].Label != "first" {
		t.Fatalf("restore %+v, %v", d, err)
	}
	run(`test "$(cat /data/app/db)" = v1 && test ! -e /data/extra && test ! -e /data/.holtdroid-snapshot && test "$(stat -c %u:%g:%a /data/app/db)" = 10123:10123:600 && test -L /data/link`)
	if err := p.DeleteSnapshot(ctx, id, s.ID); err != nil {
		t.Fatal(err)
	}
	if d, err := p.GetDevice(ctx, id); err != nil || len(d.Snapshots) != 0 {
		t.Fatalf("after delete %+v, %v", d, err)
	}
}
