package session

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// AndroidCapabilities is what Android's init and services need when the
// container isn't privileged; holtdroid-redroid trims its init files'
// capabilities to the same set (decision #173).
var AndroidCapabilities = []string{
	"CHOWN", "DAC_OVERRIDE", "DAC_READ_SEARCH", "FOWNER", "FSETID", "KILL", "SETGID", "SETUID", "SETPCAP",
	"NET_BIND_SERVICE", "NET_ADMIN", "NET_RAW", "IPC_LOCK", "SYS_CHROOT", "SYS_PTRACE", "SYS_ADMIN", "SYS_BOOT",
	"SYS_NICE", "SYS_RESOURCE", "WAKE_ALARM", "BLOCK_SUSPEND", "BPF",
}

// CharMajor parses /proc/devices and returns the major number of a character
// device (used for binder, whose major is allocated dynamically per boot).
func CharMajor(procDevices io.Reader, name string) (int64, error) {
	s := bufio.NewScanner(procDevices)
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if line == "Block devices:" {
			break
		}
		if f := strings.Fields(line); len(f) == 2 && f[1] == name {
			return strconv.ParseInt(f[0], 10, 64)
		}
	}
	if err := s.Err(); err != nil {
		return 0, err
	}
	return 0, fmt.Errorf("no %s character device in /proc/devices: the kernel needs CONFIG_ANDROID_BINDERFS", name)
}

// StatCharDevice returns the major and minor numbers of a character device.
func StatCharDevice(path string) (int64, int64, error) {
	var st unix.Stat_t
	if err := unix.Stat(path, &st); err != nil {
		return 0, 0, err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFCHR {
		return 0, 0, &fs.PathError{Op: "stat", Path: path, Err: errors.New("not a character device")}
	}
	return int64(unix.Major(uint64(st.Rdev))), int64(unix.Minor(uint64(st.Rdev))), nil //nolint:unconvert // Rdev is int32 on darwin
}
