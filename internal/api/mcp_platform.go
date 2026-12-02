package api

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/holtdroid/holtdroid/internal/auth"
	"github.com/holtdroid/holtdroid/internal/contract"
)

func (m *mcpHandler) inspectBuildsList(ctx context.Context, p map[string]any) (string, error) {
	query := strings.ToLower(strArg(p, "query"))
	pkg := strArg(p, "package")
	src := strArg(p, "source")
	limit := min(max(intArg(p, "limit", 10), 1), 50)

	list, err := m.s.listArtifacts(ctx, src, "", 200)
	if err != nil {
		return "", err
	}
	var matches []ArtifactView
	for _, a := range list.Items {
		if pkg != "" && artifactPackage(a) != pkg {
			continue
		}
		if query != "" && !matchesBuildQuery(a, query) {
			continue
		}
		matches = append(matches, a)
		if len(matches) >= limit {
			break
		}
	}
	if len(matches) == 0 {
		return "no builds matched; try apps.list or omit filters", nil
	}
	var b strings.Builder
	for _, a := range matches {
		label := a.FileName
		pkgName, ver, abis := "-", "?", ""
		if a.App != nil {
			label = cmp.Or(a.Meta.Title, a.App.Label, a.FileName)
			pkgName = cmp.Or(a.App.Package, "-")
			ver = cmp.Or(a.App.VersionName, "?")
			if a.App.VersionCode != 0 {
				ver = fmt.Sprintf("%s (%d)", ver, a.App.VersionCode)
			}
			abis = strings.Join(a.App.ABIs, ",")
		} else if a.Meta.Title != "" {
			label = a.Meta.Title
		}
		fmt.Fprintf(&b, "%s/%s  %s  %s  %s  [%s]\n",
			a.Source, a.ID, trimRunes(label, 36), ver, pkgName, abis)
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

func artifactPackage(a ArtifactView) string {
	if a.App != nil {
		return a.App.Package
	}
	return ""
}

func matchesBuildQuery(a ArtifactView, q string) bool {
	parts := []string{a.Source, a.FileName, a.Meta.Title, a.Meta.Note}
	if a.App != nil {
		parts = append(parts, a.App.Package, a.App.Label, a.App.VersionName)
	}
	return strings.Contains(strings.ToLower(strings.Join(parts, " ")), q)
}

func (m *mcpHandler) inspectAppsList(ctx context.Context, p map[string]any) (string, error) {
	query := strings.ToLower(strArg(p, "query"))
	limit := min(max(intArg(p, "limit", 20), 1), 100)

	list, err := m.s.listArtifacts(ctx, "", "", 500)
	if err != nil {
		return "", err
	}
	descriptions := map[string]string{}
	if infos, err := m.s.listApps(ctx); err == nil {
		for _, info := range infos {
			descriptions[info.Package] = info.Description
		}
	}

	type summary struct {
		pkg, label, latest string
		builds             int
		sources            map[string]bool
	}
	byPkg := map[string]*summary{}
	for _, a := range list.Items {
		if a.App == nil || a.App.Package == "" {
			continue
		}
		s, ok := byPkg[a.App.Package]
		if !ok {
			s = &summary{pkg: a.App.Package, sources: map[string]bool{}}
			byPkg[a.App.Package] = s
		}
		if s.label == "" {
			s.label = cmp.Or(a.App.Label, a.Meta.Title, a.FileName)
		}
		if s.latest == "" {
			s.latest = a.App.VersionName
		}
		s.builds++
		s.sources[a.Source] = true
	}

	keys := make([]string, 0, len(byPkg))
	for k := range byPkg {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var b strings.Builder
	n := 0
	for _, k := range keys {
		s := byPkg[k]
		desc := descriptions[k]
		if query != "" && !strings.Contains(strings.ToLower(s.pkg+" "+s.label+" "+desc), query) {
			continue
		}
		var srcs []string
		for src := range s.sources {
			srcs = append(srcs, src)
		}
		sort.Strings(srcs)
		line := fmt.Sprintf("%s  %s  latest:%s  builds:%d  sources:%s",
			s.pkg, trimRunes(cmp.Or(s.label, s.pkg), 32), cmp.Or(s.latest, "?"), s.builds, strings.Join(srcs, ","))
		if desc != "" {
			line += "  — " + trimRunes(desc, 60)
		}
		b.WriteString(line + "\n")
		n++
		if n >= limit {
			break
		}
	}
	if n == 0 {
		return "no apps matched", nil
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

func (m *mcpHandler) inspectProvidersList(ctx context.Context, _ map[string]any) (string, error) {
	provs := m.s.listProviders(ctx)
	if len(provs) == 0 {
		return "no providers configured", nil
	}
	var b strings.Builder
	for _, p := range provs {
		free := 0
		for _, sl := range p.Capacity.Slots {
			if sl.State == contract.SlotFree {
				free++
			}
		}
		var locs []string
		for _, l := range p.Capabilities.Locations {
			locs = append(locs, l.ID)
		}
		var screens []string
		for _, sc := range p.Capabilities.Screens {
			screens = append(screens, sc.ID)
		}
		fmt.Fprintf(&b, "%s (%s)  slots:%d/%d free  abis:%s  android:%s  screens:%s  locations:%s  caps:[wd=%v scripts=%v mitm=%v webview=%v]",
			p.Name, p.Capabilities.Kind, free, len(p.Capacity.Slots),
			strings.Join(p.Capabilities.ABIs, ","),
			cmp.Or(strings.Join(p.Capabilities.Versions, ","), "-"),
			cmp.Or(strings.Join(screens, ","), "-"),
			cmp.Or(strings.Join(locs, ","), "-"),
			p.Capabilities.WebDriver, p.Capabilities.Scripts, p.Capabilities.MITM, p.Capabilities.WebView)
		if p.Error != "" {
			fmt.Fprintf(&b, "  error:%s", p.Error)
		}
		b.WriteByte('\n')
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

func (m *mcpHandler) inspectSessionsList(ctx context.Context, p map[string]any) (string, error) {
	mineOnly := boolArg(p, "mineOnly", false)
	who, _ := auth.FromContext(ctx)
	items, errs := m.s.listSessions(ctx)
	var b strings.Builder
	now := m.s.now()
	n := 0
	for _, s := range items {
		if mineOnly && s.Owner != who.User {
			continue
		}
		fmt.Fprintf(&b, "%s/%s  state=%s  pkg=%s  owner=%s  loc=%s  idleLeft=%s\n",
			s.Provider, s.ID, s.State, s.Package, s.Owner, cmp.Or(s.Location, "-"),
			formatRemaining(s.IdleDeadline.Sub(now)))
		n++
	}
	if n == 0 {
		b.WriteString("no active sessions\n")
	}
	for _, e := range errs {
		fmt.Fprintf(&b, "provider error (%s): %s\n", e.Source, e.Message)
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

func (m *mcpHandler) inspectSessionStatus(ctx context.Context, prov, id string, _ map[string]any) (string, error) {
	p, err := m.s.provider(prov)
	if err != nil {
		return "", err
	}
	sess, err := p.Get(ctx, id)
	if err != nil {
		return "", err
	}
	view := m.s.view(ctx, prov, sess)
	now := m.s.now()
	var b strings.Builder
	fmt.Fprintf(&b, "session=%s/%s state=%s pkg=%s owner=%s slot=%s loc=%s idle=%s ttl=%s\n",
		prov, id, view.State, view.Package, view.Owner, cmp.Or(view.SlotLabel, view.Slot),
		cmp.Or(view.Location, "-"), formatRemaining(view.IdleDeadline.Sub(now)), formatRemaining(view.TTLDeadline.Sub(now)))
	if view.Reason != "" || view.Detail != "" {
		fmt.Fprintf(&b, "detail=%s %s\n", view.Reason, view.Detail)
	}
	if sess.State == contract.StateReady {
		if ac, err := m.s.agentClient(ctx, prov, id); err == nil {
			if st, err := ac.Status(ctx); err == nil {
				fmt.Fprintf(&b, "appRunning=%v recording=%q\n", st.AppRunning, st.Recording)
			}
			if targets, err := ac.Targets(ctx); err == nil && len(targets) > 0 {
				fmt.Fprintf(&b, "devtoolsTargets=%d (use web.targets for details)\n", len(targets))
			}
		}
	}
	if u := m.s.sessionPortalURL(prov, id); u != "" {
		fmt.Fprintf(&b, "sessionUrl=%s\n", u)
	}
	if sh, err := m.s.sessionWatchShare(ctx, prov, id); err == nil {
		fmt.Fprintf(&b, "watchUrl=%s\n", sh.URL)
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

func (m *mcpHandler) inspectScriptsList(ctx context.Context, p map[string]any) (string, error) {
	who, _ := auth.FromContext(ctx)
	kind := strArg(p, "kind")
	query := strings.ToLower(strArg(p, "query"))
	items, err := m.s.listScripts(ctx, who)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	n := 0
	for _, sc := range items {
		if kind != "" && sc.Kind != kind {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(sc.Name+" "+sc.Description), query) {
			continue
		}
		fmt.Fprintf(&b, "%s  kind=%s  scope=%s  name=%q", sc.ID, cmp.Or(sc.Kind, "frida"), sc.Scope, sc.Name)
		if sc.Description != "" {
			fmt.Fprintf(&b, "  — %s", trimRunes(sc.Description, 60))
		}
		b.WriteByte('\n')
		n++
	}
	if n == 0 {
		return "no scripts in library matching filters", nil
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

func (m *mcpHandler) actSessionLaunch(ctx context.Context, p map[string]any) (string, error) {
	who, _ := auth.FromContext(ctx)
	src, artID, err := m.resolveBuildChoice(ctx, p)
	if err != nil {
		return "", err
	}
	req := launchRequest{
		source:       src,
		artifactID:   artID,
		provider:     strArg(p, "provider"),
		slot:         strArg(p, "slot"),
		screen:       strArg(p, "screen"),
		android:      strArg(p, "android"),
		location:     strArg(p, "location"),
		webview:      strArg(p, "webview"),
		queue:        boolArg(p, "queue", false),
		saveAppData:  boolArg(p, "saveAppData", false),
		inspectHTTPS: boolArg(p, "inspectHttps", false),
		client:       "mcp",
	}
	if rec, ok := optBoolArg(p, "record"); ok {
		req.record = &rec
	}
	if dm, ok := optBoolArg(p, "darkMode"); ok {
		req.darkMode = &dm
	}
	if rawScripts, ok := p["scripts"].([]any); ok {
		for _, item := range rawScripts {
			if s, ok := item.(string); ok && s != "" {
				req.scripts = append(req.scripts, ScriptChoice{ID: s})
			} else if obj, ok := item.(map[string]any); ok {
				var sc ScriptChoice
				sc.ID, _ = obj["id"].(string)
				sc.Name, _ = obj["name"].(string)
				sc.Source, _ = obj["source"].(string)
				if params, ok := obj["params"].(map[string]any); ok {
					sc.Params = params
				}
				req.scripts = append(req.scripts, sc)
			}
		}
	}

	view, err := m.s.createSession(ctx, who, req)
	if err != nil {
		return "", err
	}
	handle := view.Provider + "/" + view.ID
	wait := boolArg(p, "wait", true)
	timeoutSec := intArg(p, "timeoutSec", 120)
	if timeoutSec <= 0 {
		timeoutSec = 120
	}
	if wait && view.State != contract.StateReady {
		wctx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSec)*time.Second)
		defer cancel()
		view = m.waitSessionReady(wctx, view)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "session=%s state=%s pkg=%s loc=%s slot=%s",
		handle, view.State, view.Package, cmp.Or(view.Location, "-"), cmp.Or(view.SlotLabel, view.Slot))
	if view.Reason != "" {
		fmt.Fprintf(&b, " reason=%s", view.Reason)
	}
	if u := m.s.sessionPortalURL(view.Provider, view.ID); u != "" {
		fmt.Fprintf(&b, "\nsessionUrl=%s", u)
	}
	if sh, err := m.s.sessionWatchShare(ctx, view.Provider, view.ID); err == nil {
		fmt.Fprintf(&b, "\nwatchUrl=%s (no-login live phone screen; share with the user or open in a ~420x860 window so they can watch live)", sh.URL)
		b.WriteString("\nnextStep=open_watchUrl (open watchUrl in your embedded browser/preview panel before running other device actions)")
	}
	return b.String(), nil
}

func (m *mcpHandler) resolveBuildChoice(ctx context.Context, p map[string]any) (string, string, error) {
	if src, id := strArg(p, "source"), strArg(p, "artifactId"); src != "" && id != "" {
		return src, id, nil
	}
	build := cmp.Or(strArg(p, "build"), strArg(p, "query"))
	if build == "" {
		return "", "", fmt.Errorf("%w: provide {source, artifactId} or {build}", contract.ErrInvalid)
	}
	if src, id, ok := strings.Cut(build, "/"); ok && src != "" && id != "" {
		if _, _, err := m.s.visibleArtifact(ctx, src, id); err == nil {
			return src, id, nil
		}
	}
	list, err := m.s.listArtifacts(ctx, "", "", 200)
	if err != nil {
		return "", "", err
	}
	q := strings.ToLower(build)
	for _, a := range list.Items {
		if strings.EqualFold(artifactPackage(a), build) || matchesBuildQuery(a, q) {
			return a.Source, a.ID, nil
		}
	}
	return "", "", fmt.Errorf("%w: no build matched %q", contract.ErrNotFound, build)
}

func (m *mcpHandler) waitSessionReady(ctx context.Context, view SessionView) SessionView {
	prov, err := m.s.provider(view.Provider)
	if err != nil {
		return view
	}
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		sess, err := prov.Get(ctx, view.ID)
		if err == nil {
			view = m.s.view(ctx, view.Provider, sess)
			if view.State == contract.StateReady || view.State == contract.StateFailed || view.State == contract.StateStopping {
				return view
			}
		}
		select {
		case <-ctx.Done():
			return view
		case <-ticker.C:
		}
	}
}

func (m *mcpHandler) actSessionInstall(ctx context.Context, prov, id string, p map[string]any) (string, error) {
	src, artID, err := m.resolveBuildChoice(ctx, p)
	if err != nil {
		return "", err
	}
	keepData := boolArg(p, "keepData", true)
	view, err := m.s.installArtifact(ctx, prov, id, src, artID, keepData)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("installed %s/%s (%s) on %s/%s keepData=%v", src, artID, view.VersionName, prov, id, keepData), nil
}

func (m *mcpHandler) actSessionExtend(ctx context.Context, prov, id string, _ map[string]any) (string, error) {
	_, sess, err := m.s.ownedSession(ctx, prov, id)
	if err != nil {
		return "", err
	}
	m.s.activity.Mark(sessionKey{prov, id})
	view := m.s.view(ctx, prov, sess)
	return fmt.Sprintf("extended %s/%s idleLeft=%s", prov, id, formatRemaining(view.IdleDeadline.Sub(m.s.now()))), nil
}

func (m *mcpHandler) actSessionStop(ctx context.Context, prov, id string, _ map[string]any) (string, error) {
	if err := m.s.stopSession(ctx, prov, id); err != nil {
		return "", err
	}
	return fmt.Sprintf("stopped %s/%s", prov, id), nil
}

func (s *Server) sessionPortalURL(provider, id string) string {
	base := strings.TrimRight(s.cfg.PublicURL, "/")
	if base == "" {
		return ""
	}
	return base + "/session/" + provider + "/" + id
}

func formatRemaining(d time.Duration) string {
	if d <= 0 {
		return "0s"
	}
	return d.Round(time.Second).String()
}

func trimRunes(s string, max int) string {
	r := []rune(strings.ReplaceAll(s, "\n", " "))
	if len(r) <= max {
		return string(r)
	}
	if max <= 1 {
		return "…"
	}
	return string(r[:max-1]) + "…"
}

func strArg(m map[string]any, key string) string {
	v, _ := m[key].(string)
	return strings.TrimSpace(v)
}

func boolArg(m map[string]any, key string, def bool) bool {
	if b, ok := optBoolArg(m, key); ok {
		return b
	}
	return def
}

func optBoolArg(m map[string]any, key string) (bool, bool) {
	if m == nil {
		return false, false
	}
	b, ok := m[key].(bool)
	return b, ok
}

func intArg(m map[string]any, key string, def int) int {
	if m == nil {
		return def
	}
	switch v := m[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case int64:
		return int(v)
	default:
		return def
	}
}

func intSliceArg(m map[string]any, key string) []int {
	raw, ok := m[key].([]any)
	if !ok {
		return nil
	}
	out := make([]int, 0, len(raw))
	for _, x := range raw {
		if f, ok := x.(float64); ok {
			out = append(out, int(f))
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
