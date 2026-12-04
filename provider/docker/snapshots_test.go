package docker

import (
	"errors"
	"testing"

	"github.com/holtdroid/holtdroid/contract"
)

func TestReserveSpace(t *testing.T) {
	p := &Provider{cfg: DefaultConfig()}
	disk := diskProbe{avail: 30 << 30, total: 100 << 30}
	release, err := p.reserveSpace(disk, 15<<30)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.reserveSpace(disk, 10<<30); !errors.Is(err, contract.ErrNoSpace) {
		t.Fatalf("a second copy sharing the reserve = %v, want ErrNoSpace", err)
	}
	release()
	release, err = p.reserveSpace(disk, 10<<30)
	if err != nil {
		t.Fatalf("after release: %v", err)
	}
	release()
	if p.reserved != 0 {
		t.Fatalf("reserved %d after all releases", p.reserved)
	}
}
