---
title: AWS (EKS)
description: Run Holtdroid on EKS with Graviton nodes that Karpenter or Cluster Autoscaler adds on demand, S3 storage and IAM roles.
sidebar:
  order: 6.2
---

Sessions run on Ubuntu nodes in their own node pool; everything else runs on
the nodes you already have. Read [Capacity and autoscaling](/configuration/autoscaling/)
first.

:::note[What has been checked]
Elastic mode is tested on an `arm64` Ubuntu node with k3s. The AWS parts of
this page follow the vendors' documentation and haven't been run on a live EKS
cluster by the project. Try one node before you rely on it.
:::

## Recommendations

| Choice      | Recommended                      | Why                                                                    |
| ----------- | -------------------------------- | ---------------------------------------------------------------------- |
| Kubernetes  | EKS 1.35 or newer                | Image volumes for the pre-pull; older versions are in extended support |
| Node image  | Canonical's Ubuntu EKS image     | Bottlerocket has no binder, Amazon Linux very likely neither           |
| Instances   | `c8g.xlarge`, on-demand          | Two devices each, native ARM, nodes leave soon after use               |
| More memory | `m8g.2xlarge`                    | Large apps, Frida, many WebViews                                       |
| x86 builds  | `c7i.2xlarge` with `arch: amd64` | Runs `x86_64` natively and `arm64-v8a` through translation             |
| Avoid       | Fargate, Bottlerocket, `g5g`     | No privileged Pods; no binder; NVIDIA has no Mesa driver               |

On-demand prices per hour, Linux, December 2026, without disk and traffic:

| Instance      | vCPU / memory | us-east-1 | eu-central-1 |
| ------------- | ------------- | --------- | ------------ |
| `c8g.xlarge`  | 4 / 8 GiB     | $0.160    | $0.181       |
| `c8g.2xlarge` | 8 / 16 GiB    | $0.319    | $0.363       |
| `m8g.2xlarge` | 8 / 32 GiB    | $0.359    | $0.430       |
| `c7i.2xlarge` | 8 / 16 GiB    | $0.357    | $0.407       |

With two devices on a `c8g.xlarge`, a device costs $0.08 to $0.09 an hour
while its node runs. An EKS control plane is another $0.10 an hour, if you
don't have a cluster yet.

## Node pool with Karpenter

Karpenter 1.x has no Ubuntu family. The `AL2` family runs
`/etc/eks/bootstrap.sh`, which Canonical's images use too; Karpenter's docs
show this combination but don't promise it for every version.

```yaml
apiVersion: karpenter.k8s.aws/v1
kind: EC2NodeClass
metadata:
  name: holtdroid-sessions
spec:
  amiFamily: AL2
  amiSelectorTerms:
    - ssmParameter: /aws/service/canonical/ubuntu/eks/noble/1.35/stable/current/arm64/hvm/ebs-gp3/ami-id
  role: KarpenterNodeRole-my-cluster
  subnetSelectorTerms:
    - tags: { karpenter.sh/discovery: my-cluster }
  securityGroupSelectorTerms:
    - tags: { karpenter.sh/discovery: my-cluster }
  metadataOptions:
    httpTokens: required
    httpPutResponseHopLimit: 1
  blockDeviceMappings:
    - deviceName: /dev/sda1
      ebs: { volumeSize: 80Gi, volumeType: gp3, encrypted: true }
---
apiVersion: karpenter.sh/v1
kind: NodePool
metadata:
  name: holtdroid-sessions
spec:
  template:
    metadata:
      labels: { holtdroid/sessions: "true" }
    spec:
      nodeClassRef: { group: karpenter.k8s.aws, kind: EC2NodeClass, name: holtdroid-sessions }
      requirements:
        - { key: kubernetes.io/arch, operator: In, values: [arm64] }
        - { key: karpenter.sh/capacity-type, operator: In, values: [on-demand] }
        - { key: node.kubernetes.io/instance-type, operator: In, values: [c8g.xlarge, c8g.2xlarge] }
      taints:
        - { key: holtdroid/sessions, value: "true", effect: NoSchedule }
  limits: { cpu: 16 }
  disruption:
    consolidationPolicy: WhenEmpty
    consolidateAfter: 5m
```

Match the Kubernetes version in the SSM path to your cluster's.

## Node group with Cluster Autoscaler

Create a managed or self-managed node group from the same Ubuntu image, with
minimum size 0, the label `holtdroid/sessions=true` and the taint above. So
that the autoscaler knows them while the group is empty, tag its Auto Scaling
group:

```text
k8s.io/cluster-autoscaler/node-template/label/holtdroid/sessions = true
k8s.io/cluster-autoscaler/node-template/taint/holtdroid/sessions = true:NoSchedule
```

## Chart values

```yaml
providers:
  emulator:
    enabled: true
    mode: elastic
    arch: arm64
    slots: 8
    elastic: { spare: 0 }
    nodeSelector: { holtdroid/sessions: "true" }
    tolerations:
      - { key: holtdroid/sessions, operator: Equal, value: "true", effect: NoSchedule }
    redroid:
      gpu: ""
      resources:
        requests: { cpu: 1500m, memory: 2560Mi }
        limits: { memory: 4Gi }
    sessionDevices:
      kernelModules: [binder_linux]
      installKernelModules: true
```

If the nodes have no `/var/run/nri/nri.sock`, their containerd is older than
2.0 or has NRI off: enable it in the node's containerd config, or set
`redroid.privileged: true` and load binder in the node's user data instead.

## Storage and IAM

Use S3 without keys. Give the api's service account a role through EKS Pod
Identity or IRSA and leave `accessKey` and `secretKey` out:

```yaml
storage:
  type: s3
  s3:
    endpoint: https://s3.eu-central-1.amazonaws.com
    region: eu-central-1
    bucket: my-holtdroid
    prefix: cache/
```

The role needs `s3:GetObject`, `s3:PutObject`, `s3:DeleteObject` and
`s3:ListBucket`. The same settings work for [sources](/sources/s3/) and for
the [database](/configuration/database/) replica.

## Network

- **Turn on NetworkPolicy** in the VPC CNI add-on
  (`{"enableNetworkPolicy": "true"}`, version 1.21 or newer). It is off by
  default, and without it the chart's rules that keep Android out of your VPC
  do nothing.
- **Block instance credentials**: IMDSv2 with a hop limit of 1, as above.
- **ALB**: raise `idle_timeout.timeout_seconds` to 3600 for the screen's
  WebSockets.
- **SSH gateway**: it is plain TCP, so it needs an NLB
  (`sshGateway.service.type: LoadBalancer`), not the ALB.
