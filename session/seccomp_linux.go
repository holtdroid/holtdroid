//go:build linux

package session

import (
	"github.com/moby/profiles/seccomp"
	specs "github.com/opencontainers/runtime-spec/specs-go"
)

// AndroidSeccomp returns Docker's default seccomp profile for Android's
// capabilities (plus any extra capabilities) with userfaultfd added for ART's
// concurrent mark-compact GC (decision #173).
func AndroidSeccomp(extraCaps ...string) (*specs.LinuxSeccomp, error) {
	caps := make([]string, 0, len(AndroidCapabilities)+len(extraCaps))
	for _, c := range AndroidCapabilities {
		caps = append(caps, "CAP_"+c)
	}
	for _, c := range extraCaps {
		caps = append(caps, "CAP_"+c)
	}
	sp, err := seccomp.GetDefaultProfile(&specs.Spec{Process: &specs.Process{Capabilities: &specs.LinuxCapabilities{Bounding: caps}}})
	if err != nil {
		return nil, err
	}
	sp.Syscalls = append(sp.Syscalls, specs.LinuxSyscall{Names: []string{"userfaultfd"}, Action: specs.ActAllow})
	return sp, nil
}
