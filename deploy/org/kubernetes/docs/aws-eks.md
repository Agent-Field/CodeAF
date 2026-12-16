# Amazon EKS

This guide is for operators creating an Amazon EKS cluster that meets the codeaf organization requirements and deploying the chart behind an AWS Application Load Balancer. By the end, you will have an EKS cluster with NetworkPolicies, `gp3` storage, a dedicated runner node group, and an ACM-backed Ingress ready for the install steps.

> [!NOTE]
> This guide was written from AWS documentation and has not yet been run end to end by us. Verify each `[check]` step on your cluster—especially the runner fence probe—before inviting users.

## Prerequisites

- AWS CLI (`aws`), `eksctl` (0.184.0 or newer; `eksctl version`), `kubectl`, `helm`, and `python3`.
- An **ACM certificate** in the same AWS region covering both `org.example.com` and `relay.example.com` (for example a wildcard certificate or a certificate with both SANs).
- EKS **1.33 or newer** (recommended; its Amazon Linux 2023 AMI ships Linux 6.12+ / 6.18+). EKS 1.32 ships Linux 6.1 (Landlock ABI 2), which is untested but should meet the runner bar if Landlock is active (Bottlerocket's user-namespace sysctl still applies); prefer EKS 1.33+ for the newer kernel.

## 1. Create the cluster

Copy [`examples/aws-eks/cluster.yaml`](../examples/aws-eks/cluster.yaml), replace `CLUSTER` and `REGION`, and create the cluster:

```sh
cp deploy/org/kubernetes/examples/aws-eks/cluster.yaml my-eks-cluster.yaml
# Edit CLUSTER and REGION in my-eks-cluster.yaml
eksctl create cluster -f my-eks-cluster.yaml
```

What `cluster.yaml` configures:

- **OIDC provider (`iam.withOIDC: true`)** for add-on and controller IAM roles.
- **NetworkPolicy enforcement** on the `vpc-cni` add-on (`{"enableNetworkPolicy":"true"}`). EKS does not enforce NetworkPolicies until this is turned on. You can inspect accepted add-on keys for your version with `eksctl utils describe-addon-configuration --name vpc-cni --version <version>`. If you are enabling this on an existing cluster instead of creating a new one:
  ```sh
  aws eks update-addon --cluster-name CLUSTER --addon-name vpc-cni \
    --resolve-conflicts PRESERVE \
    --configuration-values '{"enableNetworkPolicy":"true"}'
  ```
- **Org node group (`org`):** Amazon Linux 2023, `m6i.xlarge`, 1 to 3 nodes.
- **Runner node group (`runner`):** Amazon Linux 2023 on EKS 1.33+ (kernel 6.12+; 6.18 on EKS 1.36+), labelled and tainted `codeaf.dev/pool=runner:NoSchedule`.

### Runner OS notes on EKS

- **Amazon Linux 2023 (recommended on EKS 1.33+):** `CONFIG_SECURITY_LANDLOCK=y` is compiled in and SELinux is permissive by default. AWS documentation does not publish the default active LSM list or `user.max_user_namespaces` value, so check on a runner node after creation:
  ```sh
  cat /sys/kernel/security/lsm          # confirm landlock is listed
  sysctl user.max_user_namespaces       # confirm > 0
  ```
  If `landlock` is missing from `/sys/kernel/security/lsm`, add it via the kernel `lsm=` boot parameter in the node group's launch template (repeating the existing LSMs in that file). The post-install runner probe ([Runners and the fence](runners.md#verify-the-runner-with-the-probe)) settles whether the node passes.
- **Ubuntu 24.04 (`amiFamily: Ubuntu2404`):** Available on EKS > 1.31. Canonical's guide documents Ubuntu AMIs with self-managed `nodeGroups`; verify whether your `eksctl` version supports `Ubuntu2404` in `managedNodeGroups`. Also check `uname -r`, `/sys/kernel/security/lsm`, and the [Ubuntu 24.04 AppArmor note](runners.md#ubuntu-2404-apparmor-note).
- **Bottlerocket:** Not recommended by default. Bottlerocket enables Landlock, but sets `user.max_user_namespaces = 0` by default (blocking the runner fence unless overridden via `[settings.kernel.sysctl]` in node user data), and runs SELinux in enforcing mode (untested with the fence).

## 2. Configure EBS CSI permissions and the `gp3` StorageClass

Non-Auto EKS clusters require the `aws-ebs-csi-driver` add-on with IAM permissions (`AmazonEBSCSIDriverPolicyV2`) to provision EBS volumes. AWS recommends **EKS Pod Identity**; IRSA via `eksctl` also works:

```sh
eksctl create iamserviceaccount \
  --name ebs-csi-controller-sa \
  --namespace kube-system \
  --cluster CLUSTER \
  --region REGION \
  --role-name AmazonEKS_EBS_CSI_DriverRole \
  --role-only \
  --attach-policy-arn arn:aws:iam::aws:policy/AmazonEBSCSIDriverPolicyV2 \
  --approve

ROLE_ARN=$(aws iam get-role --role-name AmazonEKS_EBS_CSI_DriverRole --query 'Role.Arn' --output text)

eksctl update addon \
  --cluster CLUSTER \
  --region REGION \
  --name aws-ebs-csi-driver \
  --service-account-role-arn "$ROLE_ARN" \
  --force
```

(Managed node groups using AL2023 or Bottlerocket default to IMDS hop limit 2, which the EBS CSI node pods need. If your nodes use hop limit 1, set `node.hostNetwork: true` in the add-on configuration rather than raising the hop limit.)

Create the encrypted `gp3` StorageClass and check existing classes:

```sh
kubectl apply -f deploy/org/kubernetes/examples/aws-eks/storageclass.yaml
kubectl get storageclass
```

Always set `storageClass: gp3` explicitly in your values file rather than relying on a default StorageClass (newer EKS clusters may not mark a default class). On EKS Auto Mode, you do not install `aws-ebs-csi-driver`, but you must still create a StorageClass with provisioner `ebs.csi.eks.amazonaws.com`.

## 3. Install the AWS Load Balancer Controller

Install the AWS Load Balancer Controller in your cluster by following the official [AWS Load Balancer Controller documentation](https://kubernetes-sigs.github.io/aws-load-balancer-controller/latest/) (including its IAM policy and service account setup for your cluster). Confirm the `alb` IngressClass exists before installing the chart:

```sh
kubectl get ingressclass alb
```

## 4. Install codeaf with the EKS values

Copy [`examples/aws-eks/values.yaml`](../examples/aws-eks/values.yaml) and edit it:

```sh
cp deploy/org/kubernetes/examples/aws-eks/values.yaml my-eks-values.yaml
```

Update these EKS-specific fields in `my-eks-values.yaml`:

- `expose.ingress.annotations["alb.ingress.kubernetes.io/certificate-arn"]`: your ACM certificate ARN.
- `codeaf.trustedProxies`: your VPC CIDR (or the CIDRs of the subnets attached to the ALB; ALB nodes originate requests from private IPs in those subnets and append the client IP to `X-Forwarded-For`).
- `codeaf.publicUrl`, `codeaf.relayUrl`, `expose.codeaf.host`, `expose.relay.host`: your two DNS names.
- `codeaf.env`: your GitHub App settings.
- `tag`: a pinned 12-character commit tag.

How the EKS values configure the ALB:

- `alb.ingress.kubernetes.io/group.name: codeaf` merges the `codeaf` and `relay` Ingresses onto a single internet-facing ALB (`target-type: ip`).
- Putting exclusive ALB annotations (`scheme`, `ssl-redirect`, `load-balancer-attributes`) under `expose.ingress.annotations` applies them identically to both Ingresses; a mismatch across Ingresses in the same group causes the controller to reject the group.
- `idle_timeout.timeout_seconds=3600` raises the ALB idle timeout from the 60s default to one hour. Note that ALB also has a `client_keep_alive.seconds` default of 3600s; if hour-long streams drop at 60 minutes, check raising `client_keep_alive.seconds` above 3600 in the same `load-balancer-attributes` annotation and verify WebSocket streams end to end.
- Because ALB terminates TLS using ACM, cert-manager is not needed.

Now follow [Install on any cluster](install.md) starting at [Step 2: Create the Secret](install.md#2-create-the-secret) (skip Step 1's Traefik and cert-manager setup, and use `my-eks-values.yaml` in Steps 3 and 4). In Step 5, create CNAME or Route 53 alias records for both hostnames pointing at the ALB DNS name shown by `kubectl get ingress -n codeaf-org`.

## Next

- Continue with [Install on any cluster (from Step 2)](install.md#2-create-the-secret).
- Verify the runner fence in [Runners and the fence](runners.md).
- Review [Operations](operations.md) and [Troubleshooting](troubleshooting.md).
