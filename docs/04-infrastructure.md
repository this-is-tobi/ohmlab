# Infrastructure

## Overview

```mermaid
flowchart TB
    internet([Internet])
    lan([Local network<br/>192.168.1.0/24])

    subgraph gw["Gateway (single host)"]
        haproxy["HAProxy<br/>:80 :443 :6443"]
        pihole["PiHole (optional)<br/>:53 :5353"]
        wg["WireGuard (optional)<br/>:51820 :51821"]
        crowdsec["CrowdSec (optional)<br/>firewall bouncer"]
    end

    subgraph cluster["K3s cluster"]
        subgraph masters["Master nodes (3)"]
            m1[master-1]
            m2[master-2]
            m3[master-3]
        end
        subgraph workers["Worker nodes (n)"]
            w1[worker-1<br/>+ disk]
            w2[worker-2<br/>+ disk]
            wN[...]
        end
    end

    internet -->|443/80| haproxy
    lan -->|6443<br/>kube-apiserver| haproxy
    lan -->|DNS<br/>VPN| gw
    haproxy --> m1
    haproxy --> m2
    haproxy --> m3
    masters --- workers
```

## Gateway

A single host is configured as the gateway to the local network (handles all incoming traffic). It runs the following Docker Compose–managed services:

- [HAProxy](https://www.haproxy.org/) — load-balances incoming external HTTP/HTTPS (ports 80 & 443) onto the K3s ingress controller, and the K3s api-server traffic (port 6443) onto the master nodes.
- [PiHole](https://pi-hole.net/) *(optional)* — network-level DNS sinkhole for ad / tracker filtering.
- [WireGuard](https://www.wireguard.com/) *(optional)* — VPN access to the local network from the internet. Clients are managed via the web UI.
- [CrowdSec](https://www.crowdsec.net/) *(optional)* — open-source security engine that analyses logs (HAProxy, sshd, syslog) and blocks malicious IPs via an nftables firewall bouncer. Enrolled in the CrowdSec console for community threat intelligence. Its metrics can be published for Prometheus (`crowdsec.metrics`, see [CrowdSec](05-services.md#crowdsec)).

Auto-generated secrets (PiHole password, WireGuard password) are written back as dot-files under `inventory/group_vars/` and should be added to `vault.yml` after the first run.

## K3s cluster

The cluster runs [k3s](https://k3s.io) (lightweight Kubernetes) with the following roles:

- **3 master nodes** — control plane, fronted by HAProxy on port 6443 for HA.
- **n worker nodes** — application workloads. Workers tagged `additional_disk: true` in [inventory/hosts.yml](../ansible/inventory-example/hosts.yml) are enrolled into Longhorn for distributed block storage.

The K3s-bundled Traefik is disabled at install time and a GitOps-managed [Traefik v3](https://doc.traefik.io/traefik/) is deployed instead as the ingress controller and Gateway API implementation.

### Networking choices

Two decisions are made at install time in `inventory/group_vars/k3s.yml`, and both combinations are supported:

| Variable       | Options              | Default   | Notes                                                                                                                                                                                                                                                                                   |
| -------------- | -------------------- | --------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `k3sCni`       | `flannel` / `cilium` | `flannel` | `flannel` is K3s's bundled CNI (pod CIDR `10.42.0.0/16`). `cilium` adds eBPF, richer NetworkPolicy and Hubble, and additionally requires the `cilium` app enabled in your instance's `core.yaml`.                                                                                       |
| `k3sServiceLb` | `true` / `false`     | `true`    | `true` runs K3s's built-in ServiceLB ([klipper-lb](https://github.com/k3s-io/klipper-lb)), which binds each LoadBalancer Service's ports as host ports on every node. `false` means no LB controller — expose ingress via a static `spec.externalIPs` list, MetalLB, or Cilium LB-IPAM. |

Neither choice is one-way, and both are covered on a fresh install:

- **Starting on Cilium** — setting `k3sCni: cilium` makes the `k3s/cni` role apply Cilium immediately after the first master is up, before workers join and before the GitOps bootstrap. That ordering is mandatory rather than cosmetic: with no CNI every node stays `NotReady` and ordinary pods cannot schedule — ArgoCD's included — so the GitOps bootstrap can never be what installs the CNI. Cilium breaks the cycle because its agent and operator run on the host network and tolerate `NotReady` nodes. ArgoCD adopts the objects on its first sync; the role skips itself once a CNI is present. Set `k3sCniChartValues` to your instance's cilium values so the bootstrap render matches what ArgoCD reconciles afterwards.
- **Starting on flannel, moving later** — the shortest path to a working cluster. `scripts/cilium-migrate-node.sh` then moves a *running* cluster onto Cilium one node at a time, with per-node rollback (`scripts/cilium-rollback-node.sh`) while the window is open.

See the comments in [inventory-example/group_vars/k3s.yml](../ansible/inventory-example/group_vars/k3s.yml) for the full trade-offs and the ordering constraints (`--flannel-backend` is a K3s *critical* flag — all servers must agree).

[system-upgrade-controller](https://github.com/rancher/system-upgrade-controller) is deployed cluster-wide to perform K3s upgrades through two plans (control-plane nodes one at a time, then the workers), inside a nightly maintenance window, to the version pinned in the instance values (see [K3s version updates](./03-installation.md#k3s-version-updates)).

[Longhorn](https://longhorn.io/) provides distributed block storage on top of the disks of the worker nodes flagged `additional_disk: true`.

### Owning CoreDNS

k3s deploys a single-replica CoreDNS and the `kube-dns` Service (`10.43.0.10`). Every pod resolves through it, so while it runs on one node that node is a single point of failure for cluster DNS. The `ohmlab` bootstrap chart can own CoreDNS instead: several replicas spread over nodes, a PodDisruptionBudget, and a Corefile kept in git. It is off by default.

Two settings go together, in the same change:

- `k3sBundledCoreDns: false` in the inventory's `group_vars/k3s.yml`, which adds k3s's `--disable coredns` to every server.
- `coredns.enabled: true` in the instance's `core/ohmlab.yaml`, with `replicas: 2` or more and `nodeHosts` (the node names and IPs, a static list because k3s no longer maintains it).

With the flag alone nothing serves DNS and Argo CD never becomes healthy. With the chart value alone the two fight over the same objects. `scripts/ci/check-coredns-ownership.sh` fails when they disagree; the reusable `validate-instance.yml` runs it when given `k3s-vars-path`.

`--disable` is read per server, and what happens around it was measured on a three-server k3s:

- The first server restarted with the flag deletes k3s's CoreDNS, Service and RBAC within seconds. Servers still running without the flag do not put them back.
- A server restarted *without* the flag puts them back within seconds and overwrites the chart's `coredns` ConfigMap with k3s's own. With Argo CD self-healing, that is an endless fight: no server may restart without the flag once the chart owns CoreDNS.
- Applying the chart's CoreDNS the moment k3s's copy is gone restored DNS in about seven seconds, followed by a few seconds of flapping while the Service endpoints settle. Restarting the remaining servers with the flag afterwards caused no outage, and the objects and the ClusterIP stayed.

**A fresh install** needs nothing special: set both before the first run. k3s starts without CoreDNS and the bootstrap chart creates it in the same Helm release as Argo CD, so nothing waits for DNS that does not exist yet.

**An existing cluster** has a short DNS gap and Argo CD cannot close it, because it needs cluster DNS itself. Run it from the branch that holds both settings, before merging it, in a quiet window:

1. Render the chart's CoreDNS objects with your values and keep the command ready: `helm template ohmlab <chart> --namespace <argocd namespace> -f argo-cd/instances/<instance>/values/core/ohmlab.yaml --show-only templates/coredns.yaml`.
2. Roll the first server: `ohmlab provision --tags k3s-masters --limit <server>`. As soon as k3s deletes its CoreDNS (a few seconds after the restart), pipe the render to `kubectl apply --server-side --force-conflicts -f -`.
3. Check that `kube-dns` keeps `10.43.0.10` and that the Deployment is ready on different nodes, then roll the other servers one at a time the same way.
4. Merge the branch. Argo CD adopts the objects, which already match its render.

The reverse (back to k3s's CoreDNS) has not been rehearsed. Keep `nodeHosts` in step with the nodes you add or remove, and note that k3s upgrades no longer move the CoreDNS image: Renovate bumps `coredns.image` in the chart.

## Ansible roles

All Ansible roles live under `ansible/roles/` and follow a consistent structure (`tasks/`, `defaults/`, `meta/`, `templates/`, `handlers/`).

| Scope   | Role             | Description                                                              |
| ------- | ---------------- | ------------------------------------------------------------------------ |
| common  | `hostname`       | Set hostname and update `/etc/hosts`.                                    |
| common  | `locales`        | Configure system locales.                                                |
| common  | `ssh`            | Harden SSH via drop-in config, deploy authorized keys.                   |
| common  | `hardening`      | Disable unnecessary services, kernel sysctl hardening, `/etc/hosts`.     |
| common  | `resolv-conf`    | Manage the host `/etc/resolv.conf`, checked and reversible (optional).   |
| common  | `docker`         | Install Docker CE from the official apt repository.                      |
| common  | `upgrade`        | Rolling OS upgrade: health gates, drain, reboot, recovery checks.        |
| gateway | `haproxy`        | Deploy HAProxy via Docker Compose.                                       |
| gateway | `pihole`         | Deploy PiHole via Docker Compose (optional).                             |
| gateway | `wireguard`      | Deploy WireGuard-Easy via Docker Compose (optional).                     |
| gateway | `crowdsec`       | Deploy CrowdSec engine + firewall bouncer (optional).                    |
| k3s     | `prereq`         | K3s prerequisites — IP forwarding, cgroups, packages, kubelet DNS.       |
| k3s     | `download`       | Download the K3s binary matching the target architecture.                |
| k3s     | `storage`        | Install iSCSI/NFS packages and mount additional storage disks.           |
| k3s     | `cni`            | Bootstrap Cilium when K3s is installed without a CNI (`k3sCni: cilium`). |
| k3s     | `deploy/masters` | Deploy K3s server (master) nodes with HA cluster-init.                   |
| k3s     | `deploy/workers` | Deploy K3s agent (worker) nodes.                                         |
| k3s     | `destroy`        | Cleanly destroy a K3s installation and restore system state.             |
| k3s     | `registry`       | Configure private container registry (Harbor) on K3s nodes.              |
| k3s     | `users`          | Create Kubernetes users with x509 certificates and RBAC.                 |

### Host resolver

Two resolvers matter on a node. The kubelet's (`k3sResolvConfNameservers`, rendered by `k3s/prereq`) is what CoreDNS forwards to. The host's `/etc/resolv.conf` is what container image pulls, `apt` and Docker use, and nothing manages it unless you ask: it is whatever the installer or a DHCP client wrote, and it can differ from node to node. On a node whose file lists only an unreachable resolver, image pulls and package installs fail, and a CoreDNS pod scheduled there cannot start.

Set `hostResolvConf.enabled: true` (see [group_vars/all.yml](../ansible/inventory-example/group_vars/all.yml)) and the `common/resolv-conf` role writes the same file on every k3s node and on the gateway. It validates the settings, rewrites the file only when it differs, checks that a name resolves with the new file and puts the previous one back if not, then locks it with `chattr +i` so that a DHCP client cannot rewrite it. Try it on one node first, with `ansible-playbook` directly because `run.sh` passes no `--limit`:

```sh
cd ansible
ansible-playbook install.yml -t resolv-conf --limit <node>
```

Keep `hostResolvConf.nameservers` equal to `k3sResolvConfNameservers`, and list resolvers from two providers: one provider whose port 53 is unreachable then costs a couple of seconds per lookup, not the whole node's DNS.
