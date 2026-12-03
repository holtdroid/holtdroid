package emulator

import (
	"encoding/json"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func TestSplitImage(t *testing.T) {
	for _, tc := range []struct {
		image, host, manifest string
		ok                    bool
	}{
		{"ghcr.io/holtdroid/holtdroid-session:main", "ghcr.io", "holtdroid/holtdroid-session/manifests/main", true},
		{"registry.local:5000/team/session", "registry.local:5000", "team/session/manifests/latest", true},
		{"localhost/session:dev", "localhost", "session/manifests/dev", true},
		{"ubuntu:24.04", "registry-1.docker.io", "library/ubuntu/manifests/24.04", true},
		{"kriakiku/session:main", "registry-1.docker.io", "kriakiku/session/manifests/main", true},
		{"docker.io/kriakiku/session:main", "registry-1.docker.io", "kriakiku/session/manifests/main", true},
		{"ghcr.io/holtdroid/holtdroid-session@sha256:abc", "", "", false},
	} {
		host, manifest, ok := splitImage(tc.image)
		if host != tc.host || manifest != tc.manifest || ok != tc.ok {
			t.Errorf("%s: %q %q %v", tc.image, host, manifest, ok)
		}
	}
}

func TestParseChallenge(t *testing.T) {
	got := parseChallenge(`realm="https://ghcr.io/token",service="ghcr.io",scope="repository:a/b:pull,push"`)
	if got["realm"] != "https://ghcr.io/token" || got["service"] != "ghcr.io" || got["scope"] != "repository:a/b:pull,push" {
		t.Fatalf("%v", got)
	}
}

// fakeRegistry hands out an anonymous token and serves one tag whose digest
// the test can move.
type fakeRegistry struct {
	mu     sync.Mutex
	digest string
	heads  int
}

func (f *fakeRegistry) serve(t *testing.T) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("GET /token", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("scope") != "repository:holtdroid/holtdroid-session:pull" && r.URL.Query().Get("scope") != "repository:holtdroid/holtdroid-redroid:pull" || r.URL.Query().Get("service") != "registry" {
			http.Error(w, "bad scope", http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"token": "anon"})
	})
	mux.HandleFunc("HEAD /v2/holtdroid/{repo}/manifests/{tag}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.heads++
		if r.Header.Get("Authorization") != "Bearer anon" {
			w.Header().Set("WWW-Authenticate", `Bearer realm="`+srv.URL+`/token",service="registry",scope="repository:holtdroid/`+r.PathValue("repo")+`:pull"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if !strings.Contains(r.Header.Get("Accept"), "application/vnd.oci.image.index.v1+json") {
			w.WriteHeader(http.StatusNotAcceptable)
			return
		}
		w.Header().Set("Docker-Content-Digest", f.digest)
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func (f *fakeRegistry) set(digest string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.digest = digest
}

func prepullFixture(t *testing.T, edit func(*Config)) (*Provider, *fakeRegistry, *fake.Clientset) {
	t.Helper()
	kube := cluster()
	ds := &appsv1.DaemonSet{
		Name: "holtdroid-session-prepull", Namespace: "holtdroid",
		Spec: appsv1.DaemonSetSpec{Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "pause", Image: "pause:3.10"}}}}},
	}
	if _, err := kube.AppsV1().DaemonSets("holtdroid").Create(t.Context(), ds, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	reg := &fakeRegistry{digest: "sha256:one"}
	srv := reg.serve(t)
	p := newProvider(t, kube, func(c *Config) {
		c.ImagePullPolicy = "Always"
		c.Prepull.DaemonSet = "holtdroid-session-prepull"
		if edit != nil {
			edit(c)
		}
	})
	p.log = slog.New(slog.DiscardHandler)
	p.registry.base = func(string) string { return srv.URL }
	return p, reg, kube
}

func prepullDS(t *testing.T, kube *fake.Clientset) *appsv1.DaemonSet {
	t.Helper()
	ds, err := kube.AppsV1().DaemonSets("holtdroid").Get(t.Context(), "holtdroid-session-prepull", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return ds
}

// refresh runs a refresh and, like the apiserver, bumps the generation when
// the DaemonSet's spec changed.
func refresh(t *testing.T, p *Provider, kube *fake.Clientset) {
	t.Helper()
	before := prepullDS(t, kube)
	if err := p.refreshPrepull(t.Context()); err != nil {
		t.Fatal(err)
	}
	after := prepullDS(t, kube)
	if !reflect.DeepEqual(before.Spec, after.Spec) {
		after.Generation++
		if _, err := kube.AppsV1().DaemonSets("holtdroid").Update(t.Context(), after, metav1.UpdateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
}

func setRollout(t *testing.T, kube *fake.Clientset, done bool) {
	t.Helper()
	ds := prepullDS(t, kube)
	ds.Status = appsv1.DaemonSetStatus{ObservedGeneration: ds.Generation, DesiredNumberScheduled: 4, UpdatedNumberScheduled: 4, NumberAvailable: 4}
	if !done {
		ds.Status.UpdatedNumberScheduled, ds.Status.NumberAvailable, ds.Status.NumberUnavailable = 3, 3, 1
	}
	if _, err := kube.AppsV1().DaemonSets("holtdroid").Update(t.Context(), ds, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
}

func volumeRefs(ds *appsv1.DaemonSet) map[string]string {
	out := map[string]string{}
	for _, v := range ds.Spec.Template.Spec.Volumes {
		if v.Image == nil {
			out[v.Name] = ""
			continue
		}
		out[v.Name] = v.Image.Reference + " " + string(v.Image.PullPolicy)
	}
	return out
}

const (
	sessionMain = "ghcr.io/holtdroid/holtdroid-session:main"
	redroid15   = "ghcr.io/holtdroid/holtdroid-redroid:15"
)

func TestRefreshPrepull(t *testing.T) {
	p, reg, kube := prepullFixture(t, nil)
	ctx := t.Context()
	patches := func() int {
		n := 0
		for _, a := range kube.Actions() {
			if a.GetVerb() == "patch" && a.GetResource().Resource == "daemonsets" {
				n++
			}
		}
		return n
	}

	for _, step := range []struct {
		name      string
		digest    string
		rollout   string
		patches   int
		pinned    bool
		reference string
	}{
		{"first resolve waits for the rollout", "sha256:one", "", 1, false, sessionMain},
		{"rollout in progress", "sha256:one", "partial", 1, false, sessionMain},
		{"rollout done", "sha256:one", "done", 1, true, sessionMain + "@sha256:one"},
		{"unchanged tag", "sha256:one", "", 1, true, sessionMain + "@sha256:one"},
		{"moved tag never uses the old digest", "sha256:two", "", 2, false, sessionMain},
		{"new rollout done", "sha256:two", "done", 2, true, sessionMain + "@sha256:two"},
	} {
		t.Run(step.name, func(t *testing.T) {
			reg.set(step.digest)
			refresh(t, p, kube)
			switch step.rollout {
			case "partial":
				setRollout(t, kube, false)
			case "done":
				setRollout(t, kube, true)
			}
			rolling, err := p.checkRollout(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if rolling == step.pinned {
				t.Fatalf("rolling %v", rolling)
			}
			ref, policy := p.pullRef(sessionMain)
			wantPolicy := corev1.PullAlways
			if step.pinned {
				wantPolicy = corev1.PullIfNotPresent
			}
			if ref != step.reference || policy != wantPolicy {
				t.Fatalf("pullRef %s %s, want %s %s", ref, policy, step.reference, wantPolicy)
			}
			if got := patches(); got != step.patches {
				t.Fatalf("%d patches, want %d", got, step.patches)
			}
			ds := prepullDS(t, kube)
			d := step.digest
			if got, want := ds.Spec.Template.Annotations[annotationImageDigest], `{"`+redroid15+`":"`+redroid15+`@`+d+`","`+sessionMain+`":"`+sessionMain+`@`+d+`"}`; got != want {
				t.Fatalf("annotation %s, want %s", got, want)
			}
			if got, want := volumeRefs(ds), map[string]string{
				"session":    sessionMain + "@" + d + " IfNotPresent",
				"redroid-15": redroid15 + "@" + d + " IfNotPresent",
			}; !maps.Equal(got, want) {
				t.Fatalf("volumes %v, want %v", got, want)
			}
			c := ds.Spec.Template.Spec.Containers
			if len(c) != 1 || c[0].Image != "pause:3.10" || len(c[0].VolumeMounts) != 2 {
				t.Fatalf("containers %+v", c)
			}
		})
	}
}

func TestPrepullStartup(t *testing.T) {
	for _, tc := range []struct {
		name, annotated string
		pinned          bool
	}{
		{"annotation matches the registry", "sha256:one", true},
		{"stale annotation waits for the new rollout", "sha256:old", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, reg, kube := prepullFixture(t, nil)
			reg.set(tc.annotated)
			refresh(t, p, kube)
			setRollout(t, kube, true)
			restarted := newProvider(t, kube, func(c *Config) {
				c.ImagePullPolicy = "Always"
				c.Prepull.DaemonSet = "holtdroid-session-prepull"
			})
			restarted.log, restarted.registry = p.log, p.registry
			reg.set("sha256:one")
			refresh(t, restarted, kube)
			if _, err := restarted.checkRollout(t.Context()); err != nil {
				t.Fatal(err)
			}
			if _, policy := restarted.pullRef(redroid15); (policy == corev1.PullIfNotPresent) != tc.pinned {
				t.Fatalf("policy %s", policy)
			}
		})
	}
}

func TestPrepullPinnedAndPrivateImages(t *testing.T) {
	const pinned = "ghcr.io/holtdroid/holtdroid-redroid@sha256:fixed"
	const private = "registry.private.example/redroid:14"
	p, _, kube := prepullFixture(t, func(c *Config) {
		c.Redroid.Images = map[string]string{"15": pinned, "14": private}
	})
	base := p.registry.base
	p.registry.base = func(host string) string {
		if host == "registry.private.example" {
			return privateRegistry(t)
		}
		return base(host)
	}
	refresh(t, p, kube)
	setRollout(t, kube, true)
	if _, err := p.checkRollout(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got, want := volumeRefs(prepullDS(t, kube)), map[string]string{
		"session":    sessionMain + "@sha256:one IfNotPresent",
		"redroid-15": pinned + " IfNotPresent",
		"redroid-14": private + " Always",
	}; !maps.Equal(got, want) {
		t.Fatalf("volumes %v, want %v", got, want)
	}
	for _, tc := range []struct {
		image, ref string
		policy     corev1.PullPolicy
	}{
		{sessionMain, sessionMain + "@sha256:one", corev1.PullIfNotPresent},
		{pinned, pinned, corev1.PullIfNotPresent},
		{private, private, corev1.PullAlways},
	} {
		if ref, policy := p.pullRef(tc.image); ref != tc.ref || policy != tc.policy {
			t.Errorf("%s: %s %s", tc.image, ref, policy)
		}
	}
}

func privateRegistry(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("WWW-Authenticate", `Basic realm="private"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestPrepullTransientError(t *testing.T) {
	p, _, kube := prepullFixture(t, nil)
	p.registry.base = func(string) string { return "http://127.0.0.1:1" }
	if err := p.refreshPrepull(t.Context()); err == nil {
		t.Fatal("refresh succeeded with the registry down")
	}
	if ds := prepullDS(t, kube); len(ds.Spec.Template.Spec.Volumes) != 0 {
		t.Fatalf("volumes %v", ds.Spec.Template.Spec.Volumes)
	}
}

func TestPrepullActive(t *testing.T) {
	on := Prepull{Refresh: true, DaemonSet: "ds"}
	for _, tc := range []struct {
		cfg    Prepull
		policy string
		want   bool
	}{
		{on, "Always", true},
		{on, "IfNotPresent", false},
		{Prepull{Refresh: false, DaemonSet: "ds"}, "Always", false},
		{Prepull{Refresh: true}, "Always", false},
	} {
		if got := tc.cfg.active(tc.policy); got != tc.want {
			t.Errorf("%+v %s: %v", tc.cfg, tc.policy, got)
		}
	}
}

func TestPrepullOwnsOnlyItsVolumes(t *testing.T) {
	p, _, kube := prepullFixture(t, func(c *Config) {
		c.Redroid.Images = map[string]string{"15": redroid15, "14": "ghcr.io/holtdroid/holtdroid-redroid:14"}
	})
	ds := prepullDS(t, kube)
	ds.Spec.Template.Spec.Volumes = []corev1.Volume{{Name: "chart", EmptyDir: &corev1.EmptyDirVolumeSource{}}}
	if _, err := kube.AppsV1().DaemonSets("holtdroid").Update(t.Context(), ds, metav1.UpdateOptions{FieldManager: "argocd-controller"}); err != nil {
		t.Fatal(err)
	}
	refresh(t, p, kube)
	if got := len(prepullDS(t, kube).Spec.Template.Spec.Volumes); got != 4 {
		t.Fatalf("%d volumes, want 4", got)
	}
	fewer := newProvider(t, kube, func(c *Config) {
		c.ImagePullPolicy = "Always"
		c.Prepull.DaemonSet = "holtdroid-session-prepull"
	})
	fewer.log, fewer.registry = p.log, p.registry
	refresh(t, fewer, kube)
	got := volumeRefs(prepullDS(t, kube))
	if _, ok := got["redroid-14"]; ok || len(got) != 3 {
		t.Fatalf("volumes %v", got)
	}
	if _, ok := got["chart"]; !ok {
		t.Fatalf("the chart's volume is gone: %v", got)
	}
}

func TestPrepullRepairsRemovedVolumes(t *testing.T) {
	p, _, kube := prepullFixture(t, nil)
	refresh(t, p, kube)
	setRollout(t, kube, true)
	if _, err := p.checkRollout(t.Context()); err != nil {
		t.Fatal(err)
	}
	ds := prepullDS(t, kube)
	ds.Spec.Template.Spec.Volumes = slices.DeleteFunc(ds.Spec.Template.Spec.Volumes, func(v corev1.Volume) bool { return v.Name == "session" })
	ds.Generation++
	if _, err := kube.AppsV1().DaemonSets("holtdroid").Update(t.Context(), ds, metav1.UpdateOptions{FieldManager: "kubectl-edit"}); err != nil {
		t.Fatal(err)
	}
	setRollout(t, kube, true)
	refresh(t, p, kube)
	if _, policy := p.pullRef(sessionMain); policy != corev1.PullAlways {
		t.Fatalf("session image still pinned while the DaemonSet lacks it: %s", policy)
	}
	if _, policy := p.pullRef(redroid15); policy != corev1.PullIfNotPresent {
		t.Fatalf("untouched redroid image unpinned: %s", policy)
	}
	if _, ok := volumeRefs(prepullDS(t, kube))["session"]; !ok {
		t.Fatal("session volume not restored")
	}
	setRollout(t, kube, true)
	if _, err := p.checkRollout(t.Context()); err != nil {
		t.Fatal(err)
	}
	if ref, _ := p.pullRef(sessionMain); ref != sessionMain+"@sha256:one" {
		t.Fatalf("pullRef %s after the repair rolled out", ref)
	}
}

func TestPrepullReleaseWhenRefreshIsOff(t *testing.T) {
	for _, tc := range []struct {
		name    string
		applied bool
	}{
		{"removes what the provider applied", true},
		{"leaves a DaemonSet it never touched alone", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, _, kube := prepullFixture(t, nil)
			ds := prepullDS(t, kube)
			ds.Spec.Template.Spec.Volumes = []corev1.Volume{{Name: "chart", EmptyDir: &corev1.EmptyDirVolumeSource{}}}
			if _, err := kube.AppsV1().DaemonSets("holtdroid").Update(t.Context(), ds, metav1.UpdateOptions{FieldManager: "argocd-controller"}); err != nil {
				t.Fatal(err)
			}
			if tc.applied {
				refresh(t, p, kube)
			}
			kube.ClearActions()
			off := newProvider(t, kube, func(c *Config) {
				c.ImagePullPolicy = "Always"
				c.Prepull = Prepull{Refresh: false, DaemonSet: "holtdroid-session-prepull", Interval: time.Minute}
			})
			off.log = p.log
			off.RefreshPrepull(t.Context())
			patched := slices.ContainsFunc(kube.Actions(), func(a k8stesting.Action) bool { return a.GetVerb() == "patch" })
			if patched != tc.applied {
				t.Fatalf("patched %v", patched)
			}
			ds = prepullDS(t, kube)
			if got := volumeRefs(ds); !maps.Equal(got, map[string]string{"chart": ""}) {
				t.Fatalf("volumes %v", got)
			}
			if _, ok := ds.Spec.Template.Annotations[annotationImageDigest]; ok {
				t.Fatal("annotation left behind")
			}
			if m := ds.Spec.Template.Spec.Containers[0].VolumeMounts; len(m) != 0 {
				t.Fatalf("mounts left behind: %v", m)
			}
		})
	}
}
