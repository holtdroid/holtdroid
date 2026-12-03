package emulator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	appsv1ac "k8s.io/client-go/applyconfigurations/apps/v1"
	corev1ac "k8s.io/client-go/applyconfigurations/core/v1"
)

var errRegistryAuth = errors.New("the registry needs credentials")

const (
	annotationImageDigest = "holtdroid/session-image-digest"
	prepullManager        = "holtdroid-provider-emulator"
)

var rolloutPoll = 3 * time.Second

// Prepull keeps the session and redroid images cached on the nodes: the
// provider pins the prepull DaemonSet's image volumes to the digests the
// tags point to, and session Pods use a digest once the DaemonSet has pulled
// it onto every node.
type Prepull struct {
	Refresh   bool
	DaemonSet string
	Interval  time.Duration
}

func (c Prepull) active(pullPolicy string) bool {
	return c.Refresh && c.DaemonSet != "" && corev1.PullPolicy(pullPolicy) == corev1.PullAlways
}

type prepullImage struct {
	volume, image string
}

func (p *Provider) prepullImages() []prepullImage {
	out := []prepullImage{{"session", p.cfg.Image}}
	for _, v := range p.cfg.Redroid.Versions() {
		out = append(out, prepullImage{"redroid-" + strings.ReplaceAll(v, ".", "-"), p.cfg.Redroid.Images[v]})
	}
	return out
}

// pullRef is the reference and pull policy a session container uses.
func (p *Provider) pullRef(image string) (string, corev1.PullPolicy) {
	p.pinMu.Lock()
	ref, ok := p.pinned[image]
	p.pinMu.Unlock()
	if ok {
		return ref, corev1.PullIfNotPresent
	}
	return image, corev1.PullPolicy(p.cfg.ImagePullPolicy)
}

// RefreshPrepull watches the session images until ctx ends.
func (p *Provider) RefreshPrepull(ctx context.Context) {
	if !p.cfg.Prepull.active(p.cfg.ImagePullPolicy) {
		if p.cfg.Prepull.DaemonSet != "" {
			if err := p.releasePrepull(ctx); err != nil && ctx.Err() == nil {
				p.log.Warn("prepull release", "err", err)
			}
		}
		return
	}
	next := time.Now()
	for {
		if !time.Now().Before(next) {
			next = time.Now().Add(p.cfg.Prepull.Interval)
			if err := p.refreshPrepull(ctx); err != nil && ctx.Err() == nil {
				p.log.Warn("prepull refresh", "err", err)
			}
		}
		rolling, err := p.checkRollout(ctx)
		if err != nil && ctx.Err() == nil {
			p.log.Warn("prepull rollout", "err", err)
		}
		wait := time.Until(next)
		if rolling {
			wait = min(wait, rolloutPoll)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

type prepullVolume struct {
	name, ref string
	policy    corev1.PullPolicy
}

func (p *Provider) refreshPrepull(ctx context.Context) error {
	want, refs := map[string]string{}, map[string]string{}
	volumes := map[string]prepullVolume{}
	for _, img := range p.prepullImages() {
		ref, policy := img.image, corev1.PullIfNotPresent
		if _, _, tagged := splitImage(img.image); tagged {
			d, err := p.registry.digest(ctx, img.image)
			switch {
			case err == nil:
				ref = img.image + "@" + d
			case errors.Is(err, errRegistryAuth):
				policy = corev1.PullAlways
			default:
				return err
			}
		}
		refs[img.image] = ref
		if policy == corev1.PullIfNotPresent {
			want[img.image] = ref
		}
		volumes[img.image] = prepullVolume{img.volume, ref, policy}
	}
	annotation, err := json.Marshal(refs)
	if err != nil {
		return err
	}
	ds, err := p.kube.AppsV1().DaemonSets(p.cfg.Namespace).Get(ctx, p.cfg.Prepull.DaemonSet, metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("get daemonset: %w", err)
	}
	live := liveVolumes(ds)
	carried, all := map[string]bool{}, true
	for image, v := range volumes {
		carried[image] = live[v.name] == v
		all = all && carried[image]
	}
	p.track(want, string(annotation), slices.Collect(maps.Values(volumes)), carried)
	if ds.Spec.Template.Annotations[annotationImageDigest] == string(annotation) && all {
		return nil
	}
	if len(ds.Spec.Template.Spec.Containers) == 0 {
		return fmt.Errorf("daemonset %s has no container", ds.Name)
	}
	var vols []*corev1ac.VolumeApplyConfiguration
	var mounts []*corev1ac.VolumeMountApplyConfiguration
	for _, img := range p.prepullImages() {
		v := volumes[img.image]
		vols = append(vols, corev1ac.Volume().WithName(v.name).
			WithImage(corev1ac.ImageVolumeSource().WithReference(v.ref).WithPullPolicy(v.policy)))
		mounts = append(mounts, corev1ac.VolumeMount().WithName(v.name).WithMountPath("/prepull/"+v.name).WithReadOnly(true))
	}
	apply := appsv1ac.DaemonSet(ds.Name, ds.Namespace).WithSpec(appsv1ac.DaemonSetSpec().WithTemplate(
		corev1ac.PodTemplateSpec().
			WithAnnotations(map[string]string{annotationImageDigest: string(annotation)}).
			WithSpec(corev1ac.PodSpec().
				WithContainers(corev1ac.Container().WithName(ds.Spec.Template.Spec.Containers[0].Name).WithVolumeMounts(mounts...)).
				WithVolumes(vols...))))
	if _, err := p.kube.AppsV1().DaemonSets(ds.Namespace).Apply(ctx, apply, metav1.ApplyOptions{FieldManager: prepullManager, Force: true}); err != nil {
		return fmt.Errorf("apply daemonset: %w", err)
	}
	p.log.Info("a session image changed, pulling it onto the nodes", "images", string(annotation))
	return nil
}

// liveVolumes returns the DaemonSet's image volumes that its first container
// mounts under /prepull, by name.
func liveVolumes(ds *appsv1.DaemonSet) map[string]prepullVolume {
	mounted := map[string]bool{}
	if c := ds.Spec.Template.Spec.Containers; len(c) > 0 {
		for _, m := range c[0].VolumeMounts {
			mounted[m.Name] = mounted[m.Name] || m.MountPath == "/prepull/"+m.Name
		}
	}
	out := map[string]prepullVolume{}
	for _, v := range ds.Spec.Template.Spec.Volumes {
		if v.Image != nil && mounted[v.Name] {
			out[v.Name] = prepullVolume{v.Name, v.Image.Reference, v.Image.PullPolicy}
		}
	}
	return out
}

// releasePrepull removes the provider's volumes, mounts and annotation from
// the DaemonSet once the refresh is off.
func (p *Provider) releasePrepull(ctx context.Context) error {
	ds, err := p.kube.AppsV1().DaemonSets(p.cfg.Namespace).Get(ctx, p.cfg.Prepull.DaemonSet, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get daemonset: %w", err)
	}
	if !slices.ContainsFunc(ds.ManagedFields, func(m metav1.ManagedFieldsEntry) bool {
		return m.Manager == prepullManager && m.FieldsV1 != nil && m.FieldsV1.GetRawString() != "{}"
	}) {
		return nil
	}
	if _, err := p.kube.AppsV1().DaemonSets(ds.Namespace).Apply(ctx, appsv1ac.DaemonSet(ds.Name, ds.Namespace), metav1.ApplyOptions{FieldManager: prepullManager, Force: true}); err != nil {
		return fmt.Errorf("apply daemonset: %w", err)
	}
	p.log.Info("prepull refresh is off, removed the pinned images from the DaemonSet", "daemonset", ds.Name)
	return nil
}

// track makes want the target: images whose reference changed, or that the
// DaemonSet no longer carries, fall back to their tag until the DaemonSet has
// pulled the new one everywhere.
func (p *Provider) track(want map[string]string, annotation string, volumes []prepullVolume, carried map[string]bool) {
	p.pinMu.Lock()
	defer p.pinMu.Unlock()
	maps.DeleteFunc(p.pinned, func(image, ref string) bool { return want[image] != ref || !carried[image] })
	if maps.Equal(p.pinned, want) {
		p.pending = nil
		return
	}
	p.pending = &rollout{want, annotation, volumes}
}

type rollout struct {
	refs       map[string]string
	annotation string
	volumes    []prepullVolume
}

// checkRollout publishes the pending references once the DaemonSet carrying
// them runs on every node; it reports whether a rollout is still awaited.
func (p *Provider) checkRollout(ctx context.Context) (bool, error) {
	p.pinMu.Lock()
	pending := p.pending
	p.pinMu.Unlock()
	if pending == nil {
		return false, nil
	}
	ds, err := p.kube.AppsV1().DaemonSets(p.cfg.Namespace).Get(ctx, p.cfg.Prepull.DaemonSet, metav1.GetOptions{})
	if err != nil {
		return true, fmt.Errorf("get daemonset: %w", err)
	}
	live := liveVolumes(ds)
	if ds.Spec.Template.Annotations[annotationImageDigest] != pending.annotation || !rolledOut(ds) ||
		slices.ContainsFunc(pending.volumes, func(v prepullVolume) bool { return live[v.name] != v }) {
		return true, nil
	}
	p.pinMu.Lock()
	defer p.pinMu.Unlock()
	if p.pending != pending {
		return true, nil
	}
	p.pinned, p.pending = pending.refs, nil
	p.log.Info("session Pods use the pre-pulled images", "images", pending.annotation)
	return false, nil
}

func rolledOut(ds *appsv1.DaemonSet) bool {
	s := ds.Status
	return s.ObservedGeneration >= ds.Generation &&
		s.UpdatedNumberScheduled == s.DesiredNumberScheduled &&
		s.NumberAvailable == s.DesiredNumberScheduled &&
		s.NumberUnavailable == 0
}

// registry resolves image tags with the OCI distribution API, signing in
// anonymously when the registry asks for a bearer token.
type registry struct {
	hc   *http.Client
	base func(host string) string
}

func newRegistry() *registry {
	return &registry{hc: &http.Client{Timeout: 30 * time.Second}, base: func(host string) string { return "https://" + host }}
}

// splitImage returns the registry host and repository path ("v2/<name>/manifests/<tag>"
// without the prefix); ok is false for references pinned by digest.
func splitImage(image string) (host, manifest string, ok bool) {
	if strings.Contains(image, "@") {
		return "", "", false
	}
	name, tag := image, "latest"
	if i := strings.LastIndex(image, ":"); i > strings.LastIndex(image, "/") {
		name, tag = image[:i], image[i+1:]
	}
	host, repo, found := strings.Cut(name, "/")
	if !found || !strings.ContainsAny(host, ".:") && host != "localhost" {
		host, repo = "registry-1.docker.io", name
		if !strings.Contains(repo, "/") {
			repo = "library/" + repo
		}
	}
	if host == "docker.io" {
		host = "registry-1.docker.io"
	}
	return host, repo + "/manifests/" + tag, true
}

var manifestTypes = strings.Join([]string{
	"application/vnd.oci.image.index.v1+json",
	"application/vnd.docker.distribution.manifest.list.v2+json",
	"application/vnd.oci.image.manifest.v1+json",
	"application/vnd.docker.distribution.manifest.v2+json",
}, ", ")

func (r *registry) digest(ctx context.Context, image string) (string, error) {
	host, manifest, ok := splitImage(image)
	if !ok {
		return "", fmt.Errorf("%s is pinned by digest", image)
	}
	target := r.base(host) + "/v2/" + manifest
	status, header, err := r.head(ctx, target, "")
	if err != nil {
		return "", err
	}
	if status == http.StatusUnauthorized {
		token, err := r.token(ctx, header.Get("WWW-Authenticate"))
		if err != nil {
			return "", err
		}
		if status, header, err = r.head(ctx, target, token); err != nil {
			return "", err
		}
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return "", fmt.Errorf("manifest %s: %w", image, errRegistryAuth)
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("manifest %s: %d %s", image, status, http.StatusText(status))
	}
	digest := header.Get("Docker-Content-Digest")
	if digest == "" {
		return "", fmt.Errorf("manifest %s: no Docker-Content-Digest", image)
	}
	return digest, nil
}

func (r *registry) head(ctx context.Context, target, token string) (int, http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, target, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Accept", manifestTypes)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := r.hc.Do(req)
	if err != nil {
		return 0, nil, err
	}
	resp.Body.Close()
	return resp.StatusCode, resp.Header, nil
}

func (r *registry) token(ctx context.Context, challenge string) (string, error) {
	scheme, params, _ := strings.Cut(challenge, " ")
	if !strings.EqualFold(scheme, "Bearer") {
		return "", fmt.Errorf("registry wants %q auth, only anonymous bearer tokens are supported: %w", scheme, errRegistryAuth)
	}
	p := parseChallenge(params)
	if p["realm"] == "" {
		return "", errors.New("registry auth challenge has no realm")
	}
	u, err := url.Parse(p["realm"])
	if err != nil {
		return "", fmt.Errorf("registry auth realm: %w", err)
	}
	q := u.Query()
	for _, k := range []string{"service", "scope"} {
		if p[k] != "" {
			q.Set(k, p[k])
		}
	}
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	resp, err := r.hc.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return "", fmt.Errorf("registry token: %w", errRegistryAuth)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("registry token: %s", resp.Status)
	}
	var out struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return "", fmt.Errorf("registry token: %w", err)
	}
	if out.Token == "" && out.AccessToken == "" {
		return "", errors.New("registry token: empty")
	}
	if out.Token != "" {
		return out.Token, nil
	}
	return out.AccessToken, nil
}

// parseChallenge reads `realm="…",service="…",scope="…"`; values are quoted
// and may contain commas.
func parseChallenge(s string) map[string]string {
	out := map[string]string{}
	for s != "" {
		key, rest, ok := strings.Cut(strings.TrimLeft(s, " ,"), "=")
		if !ok {
			break
		}
		var val string
		if strings.HasPrefix(rest, `"`) {
			end := strings.Index(rest[1:], `"`)
			if end < 0 {
				val, rest = rest[1:], ""
			} else {
				val, rest = rest[1:end+1], rest[end+2:]
			}
		} else {
			val, rest, _ = strings.Cut(rest, ",")
		}
		out[strings.ToLower(strings.TrimSpace(key))] = val
		s = rest
	}
	return out
}
