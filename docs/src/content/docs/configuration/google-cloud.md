---
title: Google Cloud (GKE)
description: Run Holtdroid on GKE Standard with Ubuntu node pools that scale from zero, on Axion (arm64) or x86, with Cloud Storage.
sidebar:
  order: 6.3
---

Sessions run in a GKE **Standard** node pool with the Ubuntu node image that
GKE's autoscaler grows from zero. Read
[Capacity and autoscaling](/configuration/autoscaling/) first.

:::note[What has been checked]
Elastic mode is tested on an `arm64` Ubuntu node with k3s. The GKE parts of
this page follow Google's documentation and haven't been run on a live
cluster by the project. In particular, nobody has confirmed yet that GKE's
Ubuntu kernel packages binder, so do the [check](#check-one-node-first) before
anything else.
:::

## Recommendations

| Choice     | Recommended                        | Why                                                                         |
| ---------- | ---------------------------------- | --------------------------------------------------------------------------- |
| Cluster    | Standard, 1.35 or newer            | Autopilot allows no privileged Pods or writable host paths                  |
| Node image | `ubuntu_containerd`                | Container-Optimized OS isn't confirmed to have binder                       |
| Machines   | `c4a-standard-4` (Axion)           | Two devices each, native ARM                                                |
| x86 builds | `e2-standard-8` with `arch: amd64` | Runs `x86_64` natively and `arm64-v8a` through translation                  |
| Network    | Dataplane V2                       | NetworkPolicy is always on; it can only be chosen when a cluster is created |

On-demand prices per hour, December 2026, from third-party price trackers;
check Google's calculator before you plan with them:

| Machine          | us-central1 | europe-west3 |
| ---------------- | ----------- | ------------ |
| `c4a-standard-4` | $0.180      | $0.212       |
| `c4a-standard-8` | $0.359      | $0.424       |
| `e2-standard-8`  | $0.268      | $0.345       |

GKE charges $0.10 an hour per cluster; its free tier covers one zonal
cluster.

## Check one node first

Create the pool below with `--num-nodes 1`, open a shell on the node and run:

```sh
sudo modprobe binder_linux || {
  sudo apt-get update
  sudo apt-get install -y "linux-modules-extra-$(uname -r)"
  sudo modprobe binder_linux
}
grep -w binder /proc/devices
ls /dev/dma_heap/system /var/run/nri/nri.sock
```

If `binder` shows up, the chart can do the same on every new node. If it
doesn't, this node image can't run Android.

## Node pool

```sh
gcloud container node-pools create holtdroid-sessions \
  --cluster my-cluster --location europe-west3-a \
  --machine-type c4a-standard-4 \
  --image-type ubuntu_containerd \
  --disk-type hyperdisk-balanced --disk-size 80 \
  --num-nodes 0 \
  --enable-autoscaling --min-nodes 0 --max-nodes 4 \
  --node-labels holtdroid/sessions=true \
  --node-taints holtdroid/sessions=true:NoSchedule
```

Set labels and taints on the pool, not on nodes: the autoscaler doesn't track
labels added later. Keep another small pool for the api and system Pods.

Leave Secure Boot off (the default) unless you only load modules from
Ubuntu's own packages, which are signed.

With a ComputeClass instead of a fixed pool, set
`nodePoolConfig.imageType: ubuntu_containerd`, because auto-created pools
default to Container-Optimized OS.

## Chart values

GKE taints ARM nodes with `kubernetes.io/arch=arm64:NoSchedule`, so ARM pools
need a second toleration:

```yaml
providers:
  emulator:
    enabled: true
    mode: elastic
    arch: arm64
    slots: 8
    nodeSelector: { holtdroid/sessions: "true" }
    tolerations:
      - { key: holtdroid/sessions, operator: Equal, value: "true", effect: NoSchedule }
      - { key: kubernetes.io/arch, operator: Equal, value: arm64, effect: NoSchedule }
    redroid:
      gpu: ""
      resources:
        requests: { cpu: 1500m, memory: 2560Mi }
        limits: { memory: 4Gi }
    sessionDevices:
      kernelModules: [binder_linux]
      installKernelModules: true
```

## Cloud Storage

Holtdroid talks to Cloud Storage through its S3-compatible API, which takes
HMAC keys of a service account. Workload Identity doesn't work for it.

```yaml
storage:
  type: s3
  s3:
    endpoint: https://storage.googleapis.com
    region: europe-west3
    bucket: my-holtdroid
    prefix: cache/
    accessKey: env:S3_ACCESS_KEY
    secretKey: env:S3_SECRET_KEY
```

Set `region` to the bucket's location. Files are uploaded in one request
rather than in parts. A persistent volume (`api.persistence`) works too and is
simpler with a single api replica.

## Network

- The chart's egress rules leave out `169.254.0.0/16`, the metadata server's
  range. Test from a device's network that `169.254.169.254` doesn't answer.
- A load balancer's backend timeout also limits WebSockets: raise
  `timeoutSec` in a BackendConfig to 3600.
