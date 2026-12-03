package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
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
		var screens, rates []string
		for _, sc := range p.Capabilities.Screens {
			screens = append(screens, sc.ID)
		}
		for _, hz := range p.Capabilities.RefreshRates {
			rates = append(rates, strconv.Itoa(hz))
		}
		fmt.Fprintf(&b, "%s (%s)  slots:%d/%d free  abis:%s  android:%s  screens:%s  hz:%s  locations:%s  caps:[wd=%v scripts=%v mitm=%v webview=%v]",
			p.Name, p.Capabilities.Kind, free, len(p.Capacity.Slots),
			strings.Join(p.Capabilities.ABIs, ","),
			cmp.Or(strings.Join(p.Capabilities.Versions, ","), "-"),
			cmp.Or(strings.Join(screens, ","), "-"),
			cmp.Or(strings.Join(rates, ","), "-"),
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
	pkg := strArg(p, "package")
	query := strings.ToLower(strArg(p, "query"))
	sessHandle := strArg(p, "session")

	var prov, sessID string
	if sessHandle != "" {
		var err error
		prov, sessID, err = parseSessionHandle(sessHandle)
		if err != nil {
			return "", err
		}
		_, sess, err := m.s.ownedSession(ctx, prov, sessID)
		if err != nil {
			return "", err
		}
		if pkg == "" {
			pkg = sess.Package
		}
	}

	items, err := m.s.listScripts(ctx, who)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	n := 0
	for _, sc := range items {
		if !scriptMatchesApp(sc.Apps, pkg) {
			continue
		}
		scKind := cmp.Or(sc.Kind, KindFrida)
		if kind != "" && scKind != kind {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(sc.Slug+" "+sc.Name+" "+sc.Description+" "+strings.Join(sc.Apps, " ")), query) {
			continue
		}
		appsLabel := "*"
		if len(sc.Apps) > 0 {
			appsLabel = strings.Join(sc.Apps, ",")
		}
		fmt.Fprintf(&b, "slug=%s  id=%s  kind=%s  scope=%s  apps=%s  name=%q", cmp.Or(sc.Slug, sc.ID), sc.ID, scKind, sc.Scope, appsLabel, sc.Name)
		if len(sc.Params) > 0 {
			pnames := make([]string, 0, len(sc.Params))
			for _, pr := range sc.Params {
				pnames = append(pnames, pr.Name)
			}
			fmt.Fprintf(&b, "  params=[%s]", strings.Join(pnames, ","))
		}
		if sc.Description != "" {
			fmt.Fprintf(&b, "  — %s", trimRunes(sc.Description, 60))
		}
		b.WriteByte('\n')
		n++
	}
	if n == 0 {
		b.WriteString("no scripts in library matching filters\n")
	}

	if prov != "" {
		if ac, err := m.s.agentClient(ctx, prov, sessID); err == nil {
			if ast, err := ac.Automation(ctx); err == nil && (len(ast.Scripts) > 0 || ast.Paused || len(ast.ActiveWatchers) > 0) {
				b.WriteString("\nsession automation:\n")
				fmt.Fprintf(&b, "  running=%v paused=%v watchers=%v\n", ast.Running, ast.Paused, ast.ActiveWatchers)
				for _, s := range ast.Scripts {
					fmt.Fprintf(&b, "  - %s\n", s.Name)
				}
			}
			if fst, err := ac.Scripts(ctx); err == nil && len(fst.Scripts) > 0 {
				b.WriteString("\nsession frida:\n")
				for _, s := range fst.Scripts {
					fmt.Fprintf(&b, "  - %s\n", s.Name)
				}
			}
		}
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

func (m *mcpHandler) inspectScriptsGet(ctx context.Context, p map[string]any) (string, error) {
	ref := cmp.Or(strArg(p, "slug"), strArg(p, "id"), strArg(p, "name"), strArg(p, "ref"))
	if ref == "" {
		return "", fmt.Errorf("%w: scripts.get requires slug, id, or name", contract.ErrInvalid)
	}
	who, _ := auth.FromContext(ctx)
	st, err := m.s.findScriptByRef(ctx, who, ref)
	if err != nil {
		return "", err
	}
	v := m.s.scriptView(ctx, who, st)
	var b strings.Builder
	appsLabel := "* (all apps)"
	if len(v.Apps) > 0 {
		appsLabel = strings.Join(v.Apps, ", ")
	}
	fmt.Fprintf(&b, "id=%s\nslug=%s\nname=%q\nkind=%s\nscope=%s\ncanEdit=%v\napps=%s\n",
		v.ID, v.Slug, v.Name, cmp.Or(v.Kind, KindFrida), v.Scope, v.CanEdit, appsLabel)
	if v.Description != "" {
		fmt.Fprintf(&b, "description=%s\n", v.Description)
	}
	if len(v.Params) > 0 {
		raw, _ := json.Marshal(v.Params)
		fmt.Fprintf(&b, "params=%s\n", raw)
	}
	switch cmp.Or(v.Kind, KindFrida) {
	case KindFrida, KindAutomation:
		fmt.Fprintf(&b, "\n--- source ---\n%s\n", v.Source)
	case KindMITM:
		raw, _ := json.MarshalIndent(v.Rules, "", "  ")
		fmt.Fprintf(&b, "\n--- rules ---\n%s\n", raw)
	case KindDNS:
		raw, _ := json.MarshalIndent(v.DNS, "", "  ")
		fmt.Fprintf(&b, "\n--- dns ---\n%s\n", raw)
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

func (m *mcpHandler) actScriptsSave(ctx context.Context, p map[string]any) (string, error) {
	who, _ := auth.FromContext(ctx)
	id := strArg(p, "id")
	slug := strArg(p, "slug")
	overwrite := boolArg(p, "overwrite", true)

	var existing *storedScript
	if id != "" {
		st, err := m.s.findScript(ctx, who, id)
		if err != nil {
			return "", err
		}
		existing = &st
	} else if slug != "" && overwrite {
		if st, err := m.s.findScript(ctx, who, slug); err == nil {
			existing = &st
		} else if !errors.Is(err, contract.ErrNotFound) {
			return "", err
		}
	}

	var in ScriptInput
	if existing != nil {
		in = ScriptInput{
			Slug:        cmp.Or(slug, existing.Slug),
			Scope:       existing.Scope,
			Kind:        cmp.Or(strArg(p, "kind"), existing.Kind, KindFrida),
			Name:        cmp.Or(strArg(p, "name"), existing.Name),
			Description: existing.Description,
			Apps:        slices.Clone(existing.Apps),
			Source:      existing.Source,
			Rules:       slices.Clone(existing.Rules),
			DNS:         slices.Clone(existing.DNS),
			Params:      slices.Clone(existing.Params),
		}
		if _, ok := p["description"]; ok {
			in.Description = strArg(p, "description")
		}
		if _, ok := p["source"]; ok {
			in.Source, _ = p["source"].(string)
		}
	} else {
		in = ScriptInput{
			Slug:        slug,
			Scope:       cmp.Or(strArg(p, "scope"), ScopePersonal),
			Kind:        cmp.Or(strArg(p, "kind"), KindFrida),
			Name:        strArg(p, "name"),
			Description: strArg(p, "description"),
		}
		in.Source, _ = p["source"].(string)
	}
	if _, ok := p["apps"]; ok {
		apps, err := strSliceArg(p, "apps")
		if err != nil {
			return "", err
		}
		in.Apps = apps
	}
	if raw, ok := p["rules"]; ok && raw != nil {
		rules, err := decodeArg[[]contract.MITMRule](raw)
		if err != nil {
			return "", fmt.Errorf("%w: rules: %w", contract.ErrInvalid, err)
		}
		in.Rules = rules
	}
	if raw, ok := p["dns"]; ok && raw != nil {
		dns, err := decodeArg[[]contract.DNSRewrite](raw)
		if err != nil {
			return "", fmt.Errorf("%w: dns: %w", contract.ErrInvalid, err)
		}
		in.DNS = dns
	}
	if raw, ok := p["params"]; ok && raw != nil {
		params, err := decodeArg[[]ScriptParam](raw)
		if err != nil {
			return "", fmt.Errorf("%w: params: %w", contract.ErrInvalid, err)
		}
		in.Params = params
	}

	var (
		saved Script
		err   error
		op    = "created"
	)
	if existing != nil {
		op = "updated"
		saved, err = m.s.updateSavedScript(ctx, who, existing.ID, in)
	} else {
		saved, err = m.s.createSavedScript(ctx, who, in)
	}
	if err != nil {
		return "", err
	}
	appsLabel := "*"
	if len(saved.Apps) > 0 {
		appsLabel = strings.Join(saved.Apps, ",")
	}
	return fmt.Sprintf("script %s: slug=%s id=%s kind=%s scope=%s apps=%s name=%q",
		op, saved.Slug, saved.ID, saved.Kind, saved.Scope, appsLabel, saved.Name), nil
}

func (m *mcpHandler) actScriptsDelete(ctx context.Context, p map[string]any) (string, error) {
	ref := cmp.Or(strArg(p, "slug"), strArg(p, "id"), strArg(p, "name"), strArg(p, "ref"))
	if ref == "" {
		return "", fmt.Errorf("%w: scripts.delete requires slug, id, or name", contract.ErrInvalid)
	}
	who, _ := auth.FromContext(ctx)
	st, err := m.s.deleteSavedScript(ctx, who, ref)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("deleted script slug=%s id=%s name=%q", st.Slug, st.ID, st.Name), nil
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
		refreshRate:  intArg(p, "refreshRate", 0),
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
				sc.Slug, _ = obj["slug"].(string)
				sc.Name, _ = obj["name"].(string)
				sc.Source, _ = obj["source"].(string)
				sc.Automation, _ = obj["automation"].(string)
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

func strSliceArg(m map[string]any, key string) ([]string, error) {
	if m == nil || m[key] == nil {
		return nil, nil
	}
	raw, ok := m[key].([]any)
	if !ok {
		return nil, fmt.Errorf("%w: %s must be a JSON array of strings", contract.ErrInvalid, key)
	}
	out := make([]string, 0, len(raw))
	for _, x := range raw {
		s, ok := x.(string)
		if !ok {
			return nil, fmt.Errorf("%w: %s entries must be strings", contract.ErrInvalid, key)
		}
		out = append(out, s)
	}
	return out, nil
}

func decodeArg[T any](v any) (T, error) {
	var zero T
	b, err := json.Marshal(v)
	if err != nil {
		return zero, err
	}
	var out T
	if err := json.Unmarshal(b, &out); err != nil {
		return zero, err
	}
	return out, nil
}
