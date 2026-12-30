package emulator

import (
	"cmp"
	"fmt"
	"maps"
	"net"
	"slices"
	"strconv"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"

	"github.com/holtdroid/holtdroid/contract"
	"github.com/holtdroid/holtdroid/session"
)

const (
	labelSession = "holtdroid/session"
	labelSlot    = "holtdroid/slot"
	labelNode    = "holtdroid/node"

	annotationOwner        = "holtdroid/owner"
	annotationPackage      = "holtdroid/package"
	annotationArtifactRef  = "holtdroid/artifact-ref"
	annotationLocation     = "holtdroid/location"
	annotationScreen       = "holtdroid/screen"
	annotationAndroid      = "holtdroid/android"
	annotationRefreshRate  = "holtdroid/refresh-rate"
	annotationArch         = "holtdroid/arch"
	annotationAppData      = "holtdroid/app-data"
	annotationWebView      = "holtdroid/webview"
	annotationSaveAppData  = "holtdroid/save-app-data"
	annotationCreatedAt    = "holtdroid/created-at"
	annotationLastActivity = "holtdroid/last-activity"

	containerAndroid = session.ContainerAndroid
	containerAgent   = session.ContainerAgent
	containerVPN     = session.ContainerVPN
	containerWait    = "wait-for-devices"
	vpnConfigKey     = session.VPNConfigKey
	hostnameLabel    = "kubernetes.io/hostname"
	hostCgroup       = session.HostCgroup
)

var podSelector = map[string]string{
	"app.kubernetes.io/name":       "holtdroid-session",
	"app.kubernetes.io/managed-by": "holtdroid-provider-emulator",
}

func podName(id string) string { return "holtdroid-session-" + id }

func sessionLabels(id, slot, node string) map[string]string {
	l := map[string]string{labelSession: id, labelSlot: slot}
	if node != "" {
		l[labelNode] = node
	}
	maps.Copy(l, podSelector)
	return l
}

func (p *Provider) tolerations() []corev1.Toleration {
	out := make([]corev1.Toleration, 0, len(p.cfg.Tolerations))
	for _, t := range p.cfg.Tolerations {
		out = append(out, corev1.Toleration{
			Key:      t.Key,
			Operator: corev1.TolerationOperator(t.Operator),
			Value:    t.Value,
			Effect:   corev1.TaintEffect(t.Effect),
		})
	}
	return out
}

func androidCapabilities() []corev1.Capability {
	out := make([]corev1.Capability, len(session.AndroidCapabilities))
	for i, c := range session.AndroidCapabilities {
		out[i] = corev1.Capability(c)
	}
	return out
}

func (p *Provider) androidSecurity() *corev1.SecurityContext {
	sc := &corev1.SecurityContext{RunAsUser: new(int64(0)), RunAsGroup: new(int64(0))}
	if p.cfg.Redroid.Privileged {
		sc.Privileged = new(true)
		return sc
	}
	sc.Capabilities = &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}, Add: androidCapabilities()}
	sc.SeccompProfile = &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault}
	sc.AppArmorProfile = &corev1.AppArmorProfile{Type: corev1.AppArmorProfileTypeUnconfined}
	return sc
}

func (p *Provider) renderPod(id string, at placement, req contract.CreateSession, dev session.Device, now time.Time) *corev1.Pod {
	name := podName(id)
	created := now.UTC().Format(time.RFC3339Nano)
	location := dev.Location

	rawEnv := session.AgentEnv(session.Options{
		AgentPort:  p.cfg.AgentPort,
		TunnelPort: p.cfg.TunnelPort,
		Redroid:    p.cfg.Redroid,
		VPN:        p.cfg.VPN,
		Telemetry:  p.cfg.SessionTelemetry,
		HostCgroup: hostCgroup,
	}, id, at.slot, req, dev, now)
	env := make([]corev1.EnvVar, 0, len(rawEnv)+1)
	for _, e := range rawEnv {
		env = append(env, corev1.EnvVar{Name: e.Name, Value: e.Value})
		if e.Name == "HOLTDROID_HOSTCGROUP" {
			env = append(env, corev1.EnvVar{
				Name:      "HOLTDROID_PODUID",
				ValueFrom: &corev1.EnvVarSource{FieldRef: &corev1.ObjectFieldSelector{FieldPath: "metadata.uid"}},
			})
		}
	}

	resources, ok := p.nodeRes[at.node]
	if !ok {
		resources = p.resources
	}
	ports := []corev1.ContainerPort{
		{Name: "agent", ContainerPort: int32(p.cfg.AgentPort)},
		{Name: "tunnel", ContainerPort: int32(p.cfg.TunnelPort)},
	}
	if mp := p.cfg.SessionTelemetry.MetricsPort; mp != 0 {
		ports = append(ports, corev1.ContainerPort{Name: "metrics", ContainerPort: int32(mp)})
	}
	data := &corev1.EmptyDirVolumeSource{}
	if q, err := resource.ParseQuantity(p.cfg.Redroid.DataSize); p.cfg.Redroid.DataSize != "" && err == nil {
		data.SizeLimit = &q
	}
	volumes := []corev1.Volume{
		{Name: "data", EmptyDir: data},
		{Name: "cgroup", HostPath: &corev1.HostPathVolumeSource{Path: "/sys/fs/cgroup", Type: new(corev1.HostPathDirectory)}},
	}
	if p.cfg.VPN.Enabled() {
		volumes = append(volumes,
			corev1.Volume{Name: "tun", HostPath: &corev1.HostPathVolumeSource{Path: "/dev/net/tun", Type: new(corev1.HostPathCharDev)}},
			corev1.Volume{Name: "vpn-config", Secret: &corev1.SecretVolumeSource{SecretName: name}},
		)
	}

	androidImage, androidPull := p.pullRef(dev.Image)
	agentImage, agentPull := p.pullRef(p.cfg.Image)
	containers := []corev1.Container{
		{
			Name:            containerAndroid,
			Image:           androidImage,
			ImagePullPolicy: androidPull,
			Args:            p.cfg.Redroid.BootArgs(dev.Screen, dev.RefreshRate),
			Resources:       resources,
			SecurityContext: p.androidSecurity(),
			VolumeMounts:    []corev1.VolumeMount{{Name: "data", MountPath: "/data"}},
		},
		{
			Name:            containerAgent,
			Image:           agentImage,
			ImagePullPolicy: agentPull,
			Env:             env,
			Ports:           ports,
			Resources:       p.agentRes,
			SecurityContext: &corev1.SecurityContext{
				AllowPrivilegeEscalation: new(false),
				Capabilities:             &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}},
			},
			VolumeMounts: []corev1.VolumeMount{{Name: "cgroup", MountPath: hostCgroup, ReadOnly: true}},
			ReadinessProbe: &corev1.Probe{
				HTTPGet:       &corev1.HTTPGetAction{Path: "/v1/health", Port: intstr.FromString("agent")},
				PeriodSeconds: 2,
			},
		},
	}
	if p.cfg.VPN.Enabled() {
		containers[1].SecurityContext.Capabilities.Add = []corev1.Capability{"NET_ADMIN"}
		containers = append(containers, corev1.Container{
			Name:  containerVPN,
			Image: p.cfg.VPN.Image,
			Args:  []string{"run", "-c", "/etc/sing-box/" + vpnConfigKey},
			SecurityContext: &corev1.SecurityContext{
				Capabilities: &corev1.Capabilities{Add: []corev1.Capability{"NET_ADMIN"}},
			},
			VolumeMounts: []corev1.VolumeMount{
				{Name: "tun", MountPath: "/dev/net/tun"},
				{Name: "vpn-config", MountPath: "/etc/sing-box", ReadOnly: true},
			},
		})
	}

	var pullSecrets []corev1.LocalObjectReference
	for _, s := range p.cfg.ImagePullSecrets {
		pullSecrets = append(pullSecrets, corev1.LocalObjectReference{Name: s})
	}

	var initContainers []corev1.Container
	if at.node == "" && !p.cfg.Redroid.Privileged {
		wait, volume := waitForDevices(agentImage, agentPull, p.cfg.Namespace, p.cfg.Elastic.StartTimeout)
		initContainers = append(initContainers, wait)
		volumes = append(volumes, volume)
	}

	annotations := map[string]string{}
	for _, a := range p.cfg.PodAnnotations {
		annotations[a.Name] = a.Value
	}
	maps.Copy(annotations, map[string]string{
		annotationOwner:        req.Owner,
		annotationPackage:      req.Package,
		annotationArtifactRef:  req.ArtifactRef,
		annotationLocation:     location,
		annotationScreen:       dev.Screen.ID,
		annotationAndroid:      dev.Version,
		annotationRefreshRate:  strconv.Itoa(dev.RefreshRate),
		annotationCreatedAt:    created,
		annotationLastActivity: created,
		annotationArch:         at.arch,
	})
	if req.AppData != nil {
		annotations[annotationAppData] = string(req.AppData.Kind())
	}
	if req.WebView != nil {
		annotations[annotationWebView] = req.WebView.Version
	}
	if req.SaveAppData {
		annotations[annotationSaveAppData] = "true"
	}
	if !p.cfg.Redroid.Privileged {
		annotations[annotationDevices] = "nri"
	}

	return &corev1.Pod{
		Name:        name,
		Namespace:   p.cfg.Namespace,
		Labels:      sessionLabels(id, at.slot, at.node),
		Annotations: annotations,
		Spec: corev1.PodSpec{
			RestartPolicy:                 corev1.RestartPolicyNever,
			AutomountServiceAccountToken:  new(false),
			EnableServiceLinks:            new(false),
			TerminationGracePeriodSeconds: new(int64(5)),
			ImagePullSecrets:              pullSecrets,
			Tolerations:                   p.tolerations(),
			SecurityContext:               &corev1.PodSecurityContext{SupplementalGroupsPolicy: new(corev1.SupplementalGroupsPolicyStrict)},
			Affinity: &corev1.Affinity{
				NodeAffinity: &corev1.NodeAffinity{
					RequiredDuringSchedulingIgnoredDuringExecution: &corev1.NodeSelector{
						NodeSelectorTerms: []corev1.NodeSelectorTerm{{
							MatchExpressions: p.nodeRequirements(at),
						}},
					},
				},
			},
			InitContainers: initContainers,
			Containers:     containers,
			Volumes:        volumes,
		},
	}
}

func renderSecret(pod *corev1.Pod, config []byte) *corev1.Secret {
	return &corev1.Secret{
		Name:      pod.Name,
		Namespace: pod.Namespace,
		Labels:    pod.Labels,
		OwnerReferences: []metav1.OwnerReference{{
			APIVersion: "v1",
			Kind:       "Pod",
			Name:       pod.Name,
			UID:        pod.UID,
		}},
		Type:       corev1.SecretTypeOpaque,
		StringData: map[string]string{vpnConfigKey: string(config)},
	}
}

func podPort(pod corev1.Pod, name string, fallback int) int {
	for _, c := range pod.Spec.Containers {
		for _, port := range c.Ports {
			if port.Name == name {
				return int(port.ContainerPort)
			}
		}
	}
	return fallback
}

func (p *Provider) podSession(pod corev1.Pod) contract.Session {
	a := pod.Annotations
	created := parseTime(a[annotationCreatedAt], pod.CreationTimestamp.Time)
	state, reason := podState(pod)
	detail := ""
	if state == contract.StateProvisioning {
		detail = pending(pod)
	}
	agentURL, tunnelURL := "", ""
	if pod.Status.PodIP != "" {
		agentURL = "http://" + net.JoinHostPort(pod.Status.PodIP, strconv.Itoa(podPort(pod, "agent", p.cfg.AgentPort)))
		tunnelURL = "http://" + net.JoinHostPort(pod.Status.PodIP, strconv.Itoa(podPort(pod, "tunnel", p.cfg.TunnelPort)))
	}
	return contract.Session{
		ID:           pod.Labels[labelSession],
		Slot:         pod.Labels[labelSlot],
		SlotLabel:    p.slotLabelOf(pod.Labels[labelNode], pod.Labels[labelSlot]),
		Owner:        a[annotationOwner],
		Package:      a[annotationPackage],
		ArtifactRef:  a[annotationArtifactRef],
		Location:     a[annotationLocation],
		AppData:      contract.AppDataKind(a[annotationAppData]),
		WebView:      a[annotationWebView],
		SaveAppData:  a[annotationSaveAppData] == "true",
		State:        state,
		Reason:       reason,
		Detail:       detail,
		Capabilities: slotCapabilities(p.cfg.Redroid, a),
		AgentURL:     agentURL,
		TunnelURL:    tunnelURL,
		CreatedAt:    created,
		LastActivity: parseTime(a[annotationLastActivity], created),
	}
}

func parseTime(s string, fallback time.Time) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return fallback.UTC()
	}
	return t.UTC()
}

// gracePeriod force-deletes a Pod none of whose containers has started:
// kubelet doesn't cancel an image pull, so a graceful delete would hold the
// slot until the pull finishes.
func gracePeriod(pod corev1.Pod) *int64 {
	for _, cs := range pod.Status.ContainerStatuses {
		if cs.State.Running != nil || cs.State.Terminated != nil {
			return nil
		}
	}
	return new(int64(0))
}

// podState maps the Pod to a coarse session state; its readiness probe
// passes only once the app runs.
func podState(pod corev1.Pod) (contract.SessionState, string) {
	if pod.DeletionTimestamp != nil {
		return contract.StateStopping, ""
	}
	if pod.Status.Phase == corev1.PodFailed || pod.Status.Phase == corev1.PodSucceeded {
		return contract.StateFailed, cmp.Or(pod.Status.Message, pod.Status.Reason, terminated(pod), "pod "+string(pod.Status.Phase))
	}
	for _, cs := range pod.Status.ContainerStatuses {
		if cs.Name != containerVPN && cs.State.Terminated != nil {
			return contract.StateFailed, terminated(pod)
		}
	}
	for _, cs := range pod.Status.ContainerStatuses {
		if cs.Name != containerAgent {
			continue
		}
		switch {
		case cs.Ready:
			return contract.StateReady, ""
		case cs.State.Running != nil:
			return contract.StateBooting, ""
		}
	}
	return contract.StateProvisioning, ""
}

// pending explains what a Pod that hasn't started its device waits for.
func pending(pod corev1.Pod) string {
	if _, waiting := unscheduled(pod); waiting && isElastic(pod) {
		return "Waiting for a node, the cluster may be starting one"
	}
	for _, c := range pod.Status.Conditions {
		if c.Type == corev1.PodScheduled && c.Status == corev1.ConditionFalse {
			return cmp.Or("Waiting for the node: "+c.Message, "Waiting for the node")
		}
	}
	for _, cs := range slices.Concat(pod.Status.InitContainerStatuses, pod.Status.ContainerStatuses) {
		if cs.Name == containerWait && cs.State.Running != nil {
			return "Preparing the node for Android"
		}
		w := cs.State.Waiting
		if cs.Name == containerVPN || w == nil {
			continue
		}
		switch w.Reason {
		case "ContainerCreating", "PodInitializing", "":
			continue
		case "ErrImagePull", "ImagePullBackOff":
			return "The image " + cs.Image + " can't be pulled yet, retrying (a new build may still be publishing it)"
		}
		return w.Reason + ": " + w.Message
	}
	if len(pod.Status.ContainerStatuses) > 0 {
		return "Starting the device containers"
	}
	return ""
}

func terminated(pod corev1.Pod) string {
	for _, cs := range slices.Concat(pod.Status.InitContainerStatuses, pod.Status.ContainerStatuses) {
		if t := cs.State.Terminated; t != nil && (cs.Name != containerWait || t.ExitCode != 0) {
			return fmt.Sprintf("%s exited with code %d: %s", cs.Name, t.ExitCode, cmp.Or(t.Message, t.Reason))
		}
	}
	return ""
}
