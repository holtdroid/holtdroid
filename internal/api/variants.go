package api

import (
	"cmp"
	"context"

	"github.com/holtdroid/holtdroid/apk"
	"github.com/holtdroid/holtdroid/contract"
	"github.com/holtdroid/holtdroid/internal/auth"
	"github.com/holtdroid/holtdroid/internal/source"
)

// nativeVariant swaps a build that no candidate runs natively for the build of
// the same version that every candidate does, grouped like the portal's
// variants: same source, package and title or version name (decision #243).
func (s *Server) nativeVariant(ctx context.Context, who auth.Identity, name string, src *source.Source, a source.Artifact, meta apk.Metadata, candidates []string) (source.Artifact, bool) {
	var devices []contract.Capabilities
	for _, n := range candidates {
		caps, err := s.providers[n].Capabilities(ctx)
		if err != nil || len(caps.ABIs) == 0 {
			return a, false
		}
		devices = append(devices, caps)
	}
	native := func(abis []string) (some, all bool) {
		all = true
		for _, caps := range devices {
			ok := runsNatively(caps.ABIs, abis)
			some, all = some || ok, all && ok
		}
		return some, all
	}
	if len(devices) == 0 || len(meta.ABIs) == 0 {
		return a, false
	}
	if some, _ := native(meta.ABIs); some {
		return a, false
	}
	items, err := src.List(ctx)
	if err != nil {
		return a, false
	}
	version := cmp.Or(a.Meta.Title, meta.VersionName)
	for _, b := range items {
		if b.ID == a.ID || !b.VisibleTo(who.User, who.Admin) {
			continue
		}
		e, ok := s.cache.Lookup(ctx, name, b.ID, b.Revision)
		if !ok || e.Meta.Package != meta.Package || cmp.Or(b.Meta.Title, e.Meta.VersionName) != version {
			continue
		}
		if _, all := native(e.Meta.ABIs); all {
			return b, true
		}
	}
	return a, false
}
