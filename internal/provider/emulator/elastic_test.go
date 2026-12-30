package emulator

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/holtdroid/holtdroid/contract"
	"github.com/holtdroid/holtdroid/internal/config"
)

func elastic(c *Config) {
	c.Mode = ModeElastic
	c.Slots = 2
	c.Arch = archARM64
	c.Elastic.Names = []string{"Fox"}
}

func armNode(name string) *corev1.Node {
	n := node(name, true)
	n.Status.NodeInfo.Architecture = archARM64
	return n
}

func TestElasticFromZero(t *testing.T) {
	kube := fake.NewClientset()
	now := epoch
	p := newProvider(t, kube, elastic)
	p.now = func() time.Time { return now }
	ctx := t.Context()

	caps, err := p.Capabilities(ctx)
	if err != nil || !slices.Equal(caps.ABIs, []string{"arm64-v8a"}) {
		t.Fatalf("capabilities %v, %v", caps.ABIs, err)
	}
	if got := slotStates(t, p); len(got) != 2 || got["elastic-1"] != "free" || got["elastic-2"] != "free" {
		t.Fatalf("slots without nodes: %v", got)
	}

	first, err := p.Create(ctx, req)
	if err != nil || first.Slot != "elastic-1" || first.SlotLabel != "Fox" || !slices.Equal(first.Capabilities.ABIs, []string{"arm64-v8a"}) {
		t.Fatalf("create %+v, %v", first, err)
	}
	second, err := p.Create(ctx, req)
	if err != nil || second.SlotLabel != "Device 2" {
		t.Fatalf("second create %+v, %v", second, err)
	}
	if _, err := p.Create(ctx, req); !errors.Is(err, contract.ErrNoCapacity) {
		t.Fatalf("past slots: %v", err)
	}
	if err := p.Delete(ctx, second.ID); err != nil {
		t.Fatal(err)
	}

	setStatus(t, kube, first.ID, corev1.PodStatus{Phase: corev1.PodPending, Conditions: []corev1.PodCondition{
		{Type: corev1.PodScheduled, Status: corev1.ConditionFalse, Message: "0/3 nodes are available"},
	}})
	got, err := p.Get(ctx, first.ID)
	if err != nil || got.State != contract.StateProvisioning || !strings.HasPrefix(got.Detail, "Waiting for a node") {
		t.Fatalf("pending %+v, %v", got, err)
	}
	now = epoch.Add(11 * time.Minute)
	got, err = p.Get(ctx, first.ID)
	if err != nil || got.State != contract.StateFailed || got.Reason != "no node took the session within 10m0s: 0/3 nodes are available" {
		t.Fatalf("timed out %+v, %v", got, err)
	}

	pod, err := kube.CoreV1().Pods("holtdroid").Get(ctx, podName(first.ID), metav1.GetOptions{})
	if err != nil || pod.Status.Phase != corev1.PodFailed {
		t.Fatalf("the pod can still be scheduled: %+v, %v", pod.Status, err)
	}
}

func schedule(t *testing.T, kube *fake.Clientset, id, node string) {
	t.Helper()
	pods := kube.CoreV1().Pods("holtdroid")
	pod, err := pods.Get(t.Context(), podName(id), metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	pod.Spec.NodeName = node
	if _, err := pods.Update(t.Context(), pod, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
}

func TestElasticOnNode(t *testing.T) {
	arm := armNode("arm-1")
	arm.Spec.Taints = []corev1.Taint{{Key: "draining", Effect: corev1.TaintEffectNoSchedule}}
	kube := fake.NewClientset(arm)
	now := epoch
	p := newProvider(t, kube, elastic)
	p.now = func() time.Time { return now }
	s, err := p.Create(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	schedule(t, kube, s.ID, "arm-1")
	now = epoch.Add(time.Hour)

	inv, err := p.Inventory(t.Context())
	if err != nil || len(inv.Devices) != 2 {
		t.Fatalf("inventory %+v, %v", inv, err)
	}
	if d := inv.Devices[0]; d.Slot.Group != "arm-1" || d.Session != s.ID || d.Host == nil || d.Host.Hostname != "arm-1" {
		t.Fatalf("busy slot %+v", d)
	}
	if d := inv.Devices[1]; d.Host != nil || d.Slot.Group != "" || d.Error != "" {
		t.Fatalf("free slot %+v", d)
	}

	wait := corev1.ContainerStatus{Name: containerWait, State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}}
	setStatus(t, kube, s.ID, corev1.PodStatus{Phase: corev1.PodPending, InitContainerStatuses: []corev1.ContainerStatus{wait}})
	if got, err := p.Get(t.Context(), s.ID); err != nil || got.State != contract.StateProvisioning || got.Detail != "Preparing the node for Android" {
		t.Fatalf("waiting for devices %+v, %v", got, err)
	}
	wait.State = corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: 1, Message: "no plugin"}}
	setStatus(t, kube, s.ID, corev1.PodStatus{Phase: corev1.PodFailed, InitContainerStatuses: []corev1.ContainerStatus{wait}})
	if got, err := p.Get(t.Context(), s.ID); err != nil || got.State != contract.StateFailed || got.Reason != "wait-for-devices exited with code 1: no plugin" {
		t.Fatalf("no devices %+v, %v", got, err)
	}
}

func TestSessionsOfAnotherMode(t *testing.T) {
	kube := fake.NewClientset(node("k3s-1", true), node("k3s-2", true))
	nodes := newProvider(t, kube, func(*Config) {})
	slots := newProvider(t, kube, func(c *Config) { c.Mode, c.Slots = ModeElastic, 2 })

	old, err := nodes.Create(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	if got := slotStates(t, slots); got["elastic-1"] != "free" || got["elastic-2"] != "busy" {
		t.Fatalf("elastic with a session of mode nodes: %v", got)
	}
	if err := nodes.Delete(t.Context(), old.ID); err != nil {
		t.Fatal(err)
	}
	s, err := slots.Create(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	schedule(t, kube, s.ID, "k3s-1")
	if got := slotStates(t, nodes); got["k3s-1-1"] != "busy" || got["k3s-2-1"] != "free" {
		t.Fatalf("nodes with an elastic session: %v", got)
	}
}

func TestElasticArchFromSelector(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Mode, cfg.Slots, cfg.NodeSelector = ModeElastic, 1, "kubernetes.io/arch=arm64"
	p, err := New(cfg, fake.NewClientset(), sec)
	if err != nil {
		t.Fatal(err)
	}
	if caps, err := p.Capabilities(t.Context()); err != nil || caps.ABIs[0] != "arm64-v8a" {
		t.Fatalf("abis %v, %v", caps.ABIs, err)
	}
	cfg.Arch = archAMD64
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "contradicts") {
		t.Fatalf("conflicting arch: %v", err)
	}
}

func TestElasticMaintenance(t *testing.T) {
	p := newProvider(t, fake.NewClientset(), elastic)
	if err := p.SetMaintenance(t.Context(), contract.SetMaintenance{Slot: "elastic-1", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	s, err := p.Create(t.Context(), req)
	if err != nil || s.Slot != "elastic-2" {
		t.Fatalf("create past a held slot %+v, %v", s, err)
	}
}

func TestElasticScheduling(t *testing.T) {
	for _, privileged := range []bool{false, true} {
		p := newProvider(t, fake.NewClientset(), func(c *Config) {
			elastic(c)
			c.NodeSelector = "pool=sessions,tier in (b,a),!gpu,zone!=x"
			c.Redroid.Privileged = privileged
		})
		s, err := p.Create(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		pod, err := p.kube.CoreV1().Pods("holtdroid").Get(t.Context(), podName(s.ID), metav1.GetOptions{})
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, r := range pod.Spec.Affinity.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution.NodeSelectorTerms[0].MatchExpressions {
			got[r.Key] = string(r.Operator) + " " + strings.Join(r.Values, ",")
		}
		want := map[string]string{"kubernetes.io/arch": "In arm64", "pool": "In sessions", "tier": "In a,b", "gpu": "DoesNotExist ", "zone": "NotIn x"}
		if len(got) != len(want) {
			t.Fatalf("requirements %v", got)
		}
		for k, v := range want {
			if got[k] != v {
				t.Fatalf("requirement %s: %q, want %q", k, got[k], v)
			}
		}
		if waits := len(pod.Spec.InitContainers) == 1; waits == privileged {
			t.Fatalf("privileged %v, init containers %v", privileged, pod.Spec.InitContainers)
		}
	}
}

func TestNodesArch(t *testing.T) {
	tests := []struct {
		name  string
		arch  string
		nodes []*corev1.Node
		slots []string
		abi   string
	}{
		{"arm64 only", "", []*corev1.Node{armNode("arm-1")}, []string{"arm-1-1"}, "arm64-v8a"},
		{"mixed takes amd64", "", []*corev1.Node{armNode("arm-1"), node("x86-1", true)}, []string{"x86-1-1"}, "x86_64"},
		{"mixed, arm64 chosen", archARM64, []*corev1.Node{armNode("arm-1"), node("x86-1", true)}, []string{"arm-1-1"}, "arm64-v8a"},
		{"no nodes", "", nil, nil, "x86_64"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			kube := fake.NewClientset()
			for _, n := range tt.nodes {
				if err := kube.Tracker().Add(n); err != nil {
					t.Fatal(err)
				}
			}
			p := newProvider(t, kube, func(c *Config) { c.Arch = tt.arch })
			caps, err := p.Capabilities(t.Context())
			if err != nil || caps.ABIs[0] != tt.abi {
				t.Fatalf("abis %v, %v", caps.ABIs, err)
			}
			c, err := p.Capacity(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			for _, s := range c.Slots {
				ids = append(ids, s.ID)
			}
			if !slices.Equal(ids, tt.slots) {
				t.Fatalf("slots %v, want %v", ids, tt.slots)
			}
			if len(ids) == 0 {
				return
			}
			s, err := p.Create(t.Context(), req)
			if err != nil || s.Capabilities.ABIs[0] != tt.abi {
				t.Fatalf("session %+v, %v", s.Capabilities, err)
			}
		})
	}
}

func TestPodAnnotationsFromConfig(t *testing.T) {
	file := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(file, []byte("mode: elastic\nslots: 1\nelastic:\n  startTimeout: 7m\npodAnnotations:\n  - { name: karpenter.sh/do-not-disrupt, value: \"true\" }\n  - { name: example.com/proxyCPU, value: 100m }\n  - { name: holtdroid/owner, value: spoofed }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	if err := config.Load(file, cfg, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Elastic.StartTimeout != 7*time.Minute {
		t.Fatalf("elastic %+v", cfg.Elastic)
	}
	p, err := New(cfg, fake.NewClientset(), sec)
	if err != nil {
		t.Fatal(err)
	}
	s, err := p.Create(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	pod, err := p.kube.CoreV1().Pods("holtdroid").Get(t.Context(), podName(s.ID), metav1.GetOptions{})
	if err != nil || pod.Annotations["karpenter.sh/do-not-disrupt"] != "true" || pod.Annotations["example.com/proxyCPU"] != "100m" || pod.Annotations[annotationOwner] != req.Owner {
		t.Fatalf("annotations %v, %v", pod.Annotations, err)
	}
}

func TestDevicesReadyFile(t *testing.T) {
	p := &devicePlugin{readyFile: filepath.Join(t.TempDir(), "ready")}
	if err := p.unready(); err != nil {
		t.Fatalf("without a file: %v", err)
	}
	if _, err := p.Synchronize(t.Context(), nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p.readyFile); err != nil {
		t.Fatal(err)
	}
	if err := p.unready(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p.readyFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("still there: %v", err)
	}
}
