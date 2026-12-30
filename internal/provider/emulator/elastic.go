package emulator

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/selection"

	"github.com/holtdroid/holtdroid/contract"
	"github.com/holtdroid/holtdroid/session"
)

const (
	archAMD64 = "amd64"
	archARM64 = "arm64"

	elasticPrefix = "elastic-"

	readyDir  = "/run/holtdroid"
	readyFile = readyDir + "/session-devices"
)

// placement is where a slot's session Pod goes; node is empty for elastic
// slots.
type placement struct {
	slot, node, arch string
}

func nodeArch(n corev1.Node) string { return cmp.Or(n.Status.NodeInfo.Architecture, archAMD64) }

// nodesArch is the one architecture a provider offers: builds and WebViews
// are picked per provider, so nodes of a second architecture stay unused.
func nodesArch(nodes []corev1.Node) string {
	if len(nodes) == 0 || slices.ContainsFunc(nodes, func(n corev1.Node) bool { return nodeArch(n) == archAMD64 }) {
		return archAMD64
	}
	return nodeArch(nodes[0])
}

func (p *Provider) elasticSlots(pods []corev1.Pod) snapshot {
	running := map[string]corev1.Pod{}
	for _, pod := range pods {
		running[pod.Labels[labelSlot]] = pod
	}
	s := snapshot{pods: pods}
	for i := range p.cfg.Slots {
		id := elasticPrefix + strconv.Itoa(i+1)
		slot := contract.Slot{ID: id, Label: p.elasticLabelOf(id), State: contract.SlotFree}
		if pod, ok := running[id]; ok {
			slot.State, slot.Group = contract.SlotBusy, pod.Spec.NodeName
		}
		s.Slots = append(s.Slots, slot)
		s.places = append(s.places, placement{slot: id, arch: p.cfg.Arch})
		delete(running, id)
	}
	for range running {
		occupy(s.Slots, func(contract.Slot) bool { return true })
	}
	return s
}

// occupy marks the last matching free slot busy, for a session started under
// another mode or number of slots.
func occupy(slots []contract.Slot, match func(contract.Slot) bool) {
	for i, s := range slices.Backward(slots) {
		if s.State == contract.SlotFree && match(s) {
			slots[i].State = contract.SlotBusy
			return
		}
	}
}

func selectedArch(nodeSelector string) string {
	selector, err := labels.Parse(nodeSelector)
	if err != nil {
		return ""
	}
	arch, _ := selector.RequiresExactMatch(corev1.LabelArchStable)
	return arch
}

func (p *Provider) elasticLabelOf(slot string) string {
	i, err := strconv.Atoi(strings.TrimPrefix(slot, elasticPrefix))
	if err != nil || i < 1 {
		return slot
	}
	if i <= len(p.cfg.Elastic.Names) && p.cfg.Elastic.Names[i-1] != "" {
		return p.cfg.Elastic.Names[i-1]
	}
	return "Device " + strconv.Itoa(i)
}

var nodeOperators = map[selection.Operator]corev1.NodeSelectorOperator{
	selection.Equals:       corev1.NodeSelectorOpIn,
	selection.DoubleEquals: corev1.NodeSelectorOpIn,
	selection.In:           corev1.NodeSelectorOpIn,
	selection.NotEquals:    corev1.NodeSelectorOpNotIn,
	selection.NotIn:        corev1.NodeSelectorOpNotIn,
	selection.Exists:       corev1.NodeSelectorOpExists,
	selection.DoesNotExist: corev1.NodeSelectorOpDoesNotExist,
	selection.GreaterThan:  corev1.NodeSelectorOpGt,
	selection.LessThan:     corev1.NodeSelectorOpLt,
}

func (p *Provider) nodeRequirements(at placement) []corev1.NodeSelectorRequirement {
	if at.node != "" {
		return []corev1.NodeSelectorRequirement{{Key: hostnameLabel, Operator: corev1.NodeSelectorOpIn, Values: []string{at.node}}}
	}
	out := []corev1.NodeSelectorRequirement{{Key: corev1.LabelArchStable, Operator: corev1.NodeSelectorOpIn, Values: []string{at.arch}}}
	requirements, _ := p.selector.Requirements()
	return append(out, nodeSelectorRequirements(requirements)...)
}

func nodeSelectorRequirements(in labels.Requirements) []corev1.NodeSelectorRequirement {
	out := make([]corev1.NodeSelectorRequirement, 0, len(in))
	for _, r := range in {
		out = append(out, corev1.NodeSelectorRequirement{Key: r.Key(), Operator: nodeOperators[r.Operator()], Values: r.ValuesUnsorted()})
	}
	for _, r := range out {
		slices.Sort(r.Values)
	}
	return out
}

// waitForDevices holds the Android container back until the session-devices
// plugin serves the node: on a node added for this Pod both start at once,
// and a container created before the plugin gets no devices.
func waitForDevices(image string, pull corev1.PullPolicy, namespace string, timeout time.Duration) (corev1.Container, corev1.Volume) {
	script := fmt.Sprintf(`i=0
until [ -n "$(find %s -newermt '15 seconds ago' 2>/dev/null)" ]; do
  i=$((i+1))
  if [ $i -gt %d ]; then
    echo "the session-devices plugin didn't come up on the node, see its Pod's log" > /dev/termination-log
    exit 1
  fi
  sleep 1
done`, readyFile, int(timeout.Seconds()))
	return corev1.Container{
		Name:            containerWait,
		Image:           image,
		ImagePullPolicy: pull,
		Command:         []string{"sh", "-c", script},
		SecurityContext: &corev1.SecurityContext{
			AllowPrivilegeEscalation: new(false),
			Capabilities:             &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}},
		},
		VolumeMounts: []corev1.VolumeMount{{Name: "session-devices", MountPath: readyDir, ReadOnly: true}},
	}, corev1.Volume{
		Name:     "session-devices",
		HostPath: &corev1.HostPathVolumeSource{Path: readyDir + "/" + namespace, Type: new(corev1.HostPathDirectoryOrCreate)},
	}
}

func unscheduled(pod corev1.Pod) (string, bool) {
	if pod.Spec.NodeName != "" {
		return "", false
	}
	for _, c := range pod.Status.Conditions {
		if c.Type == corev1.PodScheduled && c.Status == corev1.ConditionFalse {
			return c.Message, true
		}
	}
	return "", true
}

func isElastic(pod corev1.Pod) bool { return pod.Labels[labelNode] == "" }

// giveUp fails a Pod that no node has taken within the start timeout. Its
// phase makes that final: the scheduler and the autoscaler leave it alone.
func (p *Provider) giveUp(ctx context.Context, pod corev1.Pod) corev1.Pod {
	message, waiting := unscheduled(pod)
	created := parseTime(pod.Annotations[annotationCreatedAt], pod.CreationTimestamp.Time)
	if !isElastic(pod) || !waiting || pod.DeletionTimestamp != nil || pod.Status.Phase == corev1.PodFailed || p.now().Sub(created) <= p.cfg.Elastic.StartTimeout {
		return pod
	}
	failed := pod.DeepCopy()
	failed.Status.Phase = corev1.PodFailed
	failed.Status.Message = strings.TrimSuffix(fmt.Sprintf("no node took the session within %s: %s", p.cfg.Elastic.StartTimeout, message), ": ")
	updated, err := p.kube.CoreV1().Pods(pod.Namespace).UpdateStatus(ctx, failed, metav1.UpdateOptions{})
	if err != nil {
		if !apierrors.IsConflict(err) && !apierrors.IsNotFound(err) {
			p.log.Warn("fail a session without a node", "pod", pod.Name, "error", err)
		}
		return pod
	}
	return *updated
}

func slotCapabilities(r session.Redroid, a map[string]string) *contract.SlotCapabilities {
	return session.SlotCapabilitiesForArch(r, a[annotationScreen], a[annotationRefreshRate], a[annotationAndroid], cmp.Or(a[annotationArch], archAMD64))
}
