//go:build !linux

package session

import specs "github.com/opencontainers/runtime-spec/specs-go"

func AndroidSeccomp(_ ...string) (*specs.LinuxSeccomp, error) { return nil, nil }
