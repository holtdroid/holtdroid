---
title: Capacity and autoscaling
description: Fixed nodes, nodes added on demand from zero, or a warm reserve, and how to run sessions on arm64 and cloud nodes.
sidebar:
  order: 6.1
---

The [emulator provider](/configuration/emulator/) decides how many devices
exist in one of two modes. Which one fits depends on where the nodes come
from.

| You have                                              | Use                                     | A launch waits for         |
| ----------------------------------------------------- | --------------------------------------- | -------------------------- |
| Your own servers, always on                           | `mode: nodes` (default)                 | nothing                    |
| A node pool that something else resizes on a schedule | `mode: nodes`                           | nothing, while nodes run   |
| A cloud with a node autoscaler, cost matters most     | `mode: elastic`                         | a new node, when none fits |
| The same, but people launch by hand all day           | `mode: elastic` with `elastic.spare: 1` | nothing, usually           |

Without Kubernetes, [`provider-docker`](/configuration/docker/) has a fixed
number of `slots` on one host.

## Fixed nodes

```yaml
providers:
  emulator:
    enabled: true
    mode: nodes
    slotsPerNode: 3
    nodeSelector: { holtdroid/sessions: "true" }
```

Every matching node that exists right now has `slotsPerNode` slots, and a
session is pinned to its slot's node. Nodes may come and go: a new one adds
its slots once it is Ready. But a launch never asks for a node. When all slots
are busy it waits in Holtdroid's queue, no Pod is created, and an autoscaler
sees nothing to do. With no node at all there are no slots.

## Nodes on demand

```yaml
providers:
  emulator:
    enabled: true
    mode: elastic
    slots: 8 # the most sessions at once; required
    arch: arm64 # what the autoscaler should add; amd64 when empty
    nodeSelector: { holtdroid/sessions: "true" }
    redroid:
      gpu: "" # cloud machines have no Mesa GPU
```

`slots` devices are always offered, also with zero nodes. A launch creates
the session's Pod right away, with `nodeSelector`, `arch` and `tolerations`
as its only placement rules:

1. If it fits on a node, the scheduler puts it there.
2. If not, it stays `Pending` and the cluster's autoscaler (Karpenter, GKE,
   Cluster Autoscaler) adds a node. The session shows "Waiting for a node".
3. On the new node the session waits for the
   [session-devices plugin](/configuration/emulator/#session-devices), then
   boots.
4. When no node takes it within `elastic.startTimeout` (10 minutes), the
   session fails for good with the scheduler's reason, and the autoscaler
   stops looking for a node. The session-devices plugin gets the same time
   again to come up on the node.

How many sessions share a node follows from the resource **requests**, not
from a number of slots, so set them to what a session really uses. See
[Sizing](#sizing).

A failed session keeps its slot until someone stops it or the idle timeout
does, as in `mode: nodes`.

`nodes` and `fillOrder` name particular nodes and are rejected in this mode.
Slot labels come from `elastic.names`; the rest are "Device 1", "Device 2", ….

:::caution
`slots` is also your cost limit. Set a limit on the autoscaler as well
(`limits` of a Karpenter NodePool, the maximum size of a node pool).
:::

### Keeping nodes alive while they are used

A session can't move to another node, so removing its node ends it. The chart
puts these annotations on session Pods (`session.podAnnotations`):

```yaml
karpenter.sh/do-not-disrupt: "true"
cluster-autoscaler.kubernetes.io/safe-to-evict: "false"
```

They stop consolidation and scale-down. They don't stop a spot interruption, a
node's expiry or a manual delete, so use on-demand nodes for people and spot
only for CI jobs that can retry.

Nodes go away after their last session. Sessions end after
`sessions.idleTimeout` (30 minutes by default), so a shorter timeout is the
simplest way to spend less.

### A warm reserve

```yaml
elastic:
  spare: 1
```

`spare` keeps room for that many more sessions with placeholder Pods of the
lowest useful priority. A launch evicts one and starts at once; the evicted
Pod goes `Pending` and the autoscaler brings the next node in the background.
The price is one session's share of a node around the clock. To pay only
during working hours, scale the Deployment `<release>-holtdroid-session-spare` with
a CronJob or KEDA. Then keep Argo CD from reverting its `replicas`, and expect
`helm upgrade` to report a conflict on that field while it is scaled by hand.

### WebDriver and CI

A test's `POST /session` waits up to `webdriver.startTimeout` (5 minutes) for
the device to be ready, the queue and a new node included. With
`mode: elastic` raise it above `elastic.startTimeout` plus the boot, to
15 minutes with the defaults, and the HTTP client's timeout with it.

## CPU architecture

`arch` is the architecture of the session nodes: `amd64` or `arm64`.

- One provider serves one architecture, since builds and WebViews are picked
  for it. In `mode: nodes` an empty `arch` is detected from the nodes; with
  both kinds present, only the `amd64` ones are used unless `arch: arm64` is
  set.
- `arm64` devices run `arm64-v8a` builds natively and can't run `x86_64`-only
  builds. Publish or sync ARM builds of Chromium for them.
- Android 11 has no `arm64` image; Android 12 to 16 do.

## Node images

Android needs the binder driver in the node's kernel, and many cloud images
don't have it.

| Node image                   | binder                                                     |
| ---------------------------- | ---------------------------------------------------------- |
| Ubuntu, kernel 6.17 or older | In `linux-modules-extra-<kernel>`, often not installed     |
| Ubuntu, kernel 7.0 on AWS    | In the base modules package                                |
| Bottlerocket                 | No                                                         |
| Amazon Linux 2023            | Very likely no (Bottlerocket's kernels are built from its) |
| Container-Optimized OS       | Not confirmed; use Ubuntu                                  |

When you can't change the nodes' bootstrap, let the chart prepare them:

```yaml
sessionDevices:
  kernelModules: [binder_linux]
  installKernelModules: true
```

A privileged init container of the session-devices DaemonSet loads the
modules in the node's namespaces. With `installKernelModules` it first
installs `linux-modules-extra` with `apt` if they are missing, which costs
one to two minutes on every new node; a node image that has them starts faster. Not
available with `redroid.privileged: true`, which has no such DaemonSet.

Check a node before you blame anything else:

```sh
grep -w binder /proc/devices   # the driver is loaded
ls /dev/dma_heap/system        # needed for the screen without a GPU
ls /var/run/nri/nri.sock       # the runtime has NRI
```

## Sizing

Without a GPU, Android draws and encodes on the CPU. As a starting point for
devices that people look at:

```yaml
redroid:
  gpu: ""
  resources:
    requests: { cpu: 1500m, memory: 2560Mi }
    limits: { memory: 4Gi }
```

That is two devices on 4 vCPUs and 8 GiB. Measure your own app and adjust;
heavy WebGL is slow without a GPU whatever the requests.

Small nodes scale down sooner: a node with room for eight sessions stays up
for the last one.

Give nodes 80 to 100 GB of disk. Each Android version takes about 3 GB
unpacked, and a device writes up to `redroid.dataSize`.

## Faster cold starts

A new node pulls the session image (~300 MB) and one Android image (~1 GB)
before its first device boots.

- Mirror both into a registry in the nodes' region and point
  `session.image.repository` and `redroid.image.repository` at it.
- Offer only the `redroid.versions` you use.
- `prepull` pulls every version onto each new node, competing with the
  waiting session. With several versions, turn it off in `mode: elastic`. It
  needs Kubernetes 1.35 in any case.

## Clouds

- [AWS (EKS)](/configuration/aws/)
- [Google Cloud (GKE)](/configuration/google-cloud/)

Any other Kubernetes works the same way if its nodes meet the
[requirements](/start/requirements/#kubernetes).
