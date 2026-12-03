package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fakeADBBin(t *testing.T, bootAfter time.Duration, shellFailures int) (ADB, string) {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	booted := filepath.Join(dir, "booted")
	getprop := "#!/bin/sh\n[ -e " + booted + " ] && echo 1 || echo 0\n"
	if err := os.WriteFile(filepath.Join(bin, "getprop"), []byte(getprop), 0o755); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(dir, "log")
	fails := filepath.Join(dir, "fails")
	if err := os.WriteFile(fails, []byte(strings.Repeat("x\n", shellFailures)), 0o644); err != nil {
		t.Fatal(err)
	}
	adb := `#!/bin/sh
shift 2
echo "$1" >>` + log + `
case "$1" in
wait-for-device) exit 0;;
shell)
  if [ -s ` + fails + ` ]; then sed -i.bak 1d ` + fails + `; echo "error: closed" >&2; exit 1; fi
  PATH=` + bin + `:$PATH exec sh -c "$2";;
esac
exit 1
`
	if err := os.WriteFile(filepath.Join(dir, "adb"), []byte(adb), 0o755); err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(bootAfter, func() { _ = os.WriteFile(booted, nil, 0o644) })
	return ADB{Bin: filepath.Join(dir, "adb"), Serial: "emulator-5554"}, log
}

func TestWaitBoot(t *testing.T) {
	tests := []struct {
		name          string
		bootAfter     time.Duration
		shellFailures int
		timeout       time.Duration
		wantErr       bool
		wantShells    int
		wantWaits     int
	}{
		{"booted", 0, 0, 5 * time.Second, false, 1, 1},
		{"boots while waiting", 400 * time.Millisecond, 0, 5 * time.Second, false, 1, 1},
		{"shell drops", 0, 1, 5 * time.Second, false, 2, 2},
		{"never boots", time.Hour, 0, 500 * time.Millisecond, true, 1, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			adb, log := fakeADBBin(t, tt.bootAfter, tt.shellFailures)
			ctx, cancel := context.WithTimeout(context.Background(), tt.timeout)
			defer cancel()
			start := time.Now()
			err := adb.WaitBoot(ctx)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v", err)
			}
			if took := time.Since(start); took > tt.timeout+2*time.Second {
				t.Fatalf("returned after %s", took)
			}
			out, _ := os.ReadFile(log)
			calls := strings.Fields(string(out))
			shells, waits := 0, 0
			for _, c := range calls {
				switch c {
				case "shell":
					shells++
				case "wait-for-device":
					waits++
				}
			}
			if shells != tt.wantShells || waits != tt.wantWaits {
				t.Fatalf("calls %v, want %d shells and %d waits", calls, tt.wantShells, tt.wantWaits)
			}
		})
	}
}
