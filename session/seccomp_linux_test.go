//go:build linux

package session

import (
	"slices"
	"testing"

	specs "github.com/opencontainers/runtime-spec/specs-go"
)

func TestAndroidSeccomp(t *testing.T) {
	sp, err := AndroidSeccomp()
	if err != nil {
		t.Fatal(err)
	}
	if sp.DefaultAction != specs.ActErrno {
		t.Errorf("default action = %s, want %s", sp.DefaultAction, specs.ActErrno)
	}
	allowed := map[string]bool{}
	for _, sc := range sp.Syscalls {
		if sc.Action == specs.ActAllow && len(sc.Args) == 0 {
			for _, n := range sc.Names {
				allowed[n] = true
			}
		}
	}
	for _, name := range []string{"userfaultfd", "mount", "bpf", "ptrace", "reboot"} {
		if !allowed[name] {
			t.Errorf("%s isn't allowed", name)
		}
	}
	for _, name := range []string{"kexec_load", "init_module", "keyctl", "clock_settime", "io_uring_setup"} {
		if allowed[name] {
			t.Errorf("%s is allowed", name)
		}
	}
	if !slices.Contains(sp.Architectures, specs.ArchX86_64) && !slices.Contains(sp.Architectures, specs.ArchAARCH64) {
		t.Errorf("architectures = %v", sp.Architectures)
	}
}
