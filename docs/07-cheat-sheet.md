# Cheat Sheet

## ohmlab CLI

The Go CLI in [cli/](../cli/) ships operational commands. Take it from the [release archives](https://github.com/this-is-tobi/ohmlab/releases), run it from the image `ghcr.io/this-is-tobi/ohmlab/cli` (which also carries kubectl, helm and the vault CLI), or `go run .` from `cli/`:

```sh
# Read-only platform health sweep: nodes, ArgoCD apps, VSO secret sync,
# Vault HA state, crashlooping pods, Kyverno violations.
# Exits non-zero when problems are found (cron/CI friendly).
ohmlab check

# Initialize/repair declarative Vault secrets (idempotent). The ohmlab
# controller does this continuously; run it by hand only to repair Vault
# without the controller, e.g. after a recovery
ohmlab vault secret --config secrets.json --auth-method token

# Repair Vault identity groups/aliases by hand (OIDC group mapping). The
# platform applies them through bank-vaults (ohmlab.vault.identity in the
# vault-operator values); this is only for a manual repair.
ohmlab vault identity --config identity.json

# Discover the active Vault raft leader
ohmlab vault leader

# Check ohmlab.fr objects (VaultSeed) without a cluster: files, or a rendered
# chart on standard input
helm template vault-operator argo-cd/apps/vault-operator -f argo-cd/instances/<instance>/values/core/vault-operator.yaml \
  --set ohmlab.vault.seeds.enabled=true --set ohmlab.vault.seeds.requireCRD=false | ohmlab validate -

# Find the in-cluster ports that do not speak TLS (read-only, through
# port-forwards). Exits non-zero when one is plaintext with nothing allowing it;
# --output json for the whole report, --all to list every port.
ohmlab audit tls --context <context>

# Fetch the cluster's kubeconfig from the first master (through Ansible and the
# inventory) and merge it into yours as a named context. --dry-run prints the
# Ansible command and the change, and runs nothing.
ohmlab kubeconfig --product <checkout of ohmlab> --name <context>

# Install the instance's bootstrap chart on its cluster: the Gateway API CRDs
# when they are missing, Argo CD alone on an empty cluster, then the whole
# chart. --dry-run prints the plan and the helm commands, and changes nothing.
ohmlab bootstrap [instance]

# Print the admin password Argo CD generated at the bootstrap, and nothing
# else, so it pipes.
ohmlab argocd password

# Run the product's playbook on the inventory's hosts (every tag but those
# that need care). Arguments after -- go to ansible-playbook. --dry-run prints
# the commands, and runs nothing.
ohmlab provision [--tags gateway,k3s] [--update] [-- --limit <host>]

# Remove k3s from every node (asks for the word yes), or upgrade the packages
# of every host, one at a time.
ohmlab provision destroy
ohmlab provision upgrade-os

# Print what a rebuild needs and the cluster cannot keep for itself (Vault's
# unseal keys and root token, each cloud replica's key and crypt passwords,
# the k3s token), for a password manager; --output writes a new 0600 file.
ohmlab storage break-glass --context <context> --k3s-token-file ansible/inventory/group_vars/.k3sToken

# Replace the secrets that open the platform, after a leak: name them, or say
# what leaked. --dry-run prints the plan, and changes nothing.
ohmlab rotate --exposed bundle --bundle <new file>

# Install the agent of a remote cluster, or repair it, and end a cluster's
# access. --dry-run prints what would be done, and changes no cluster.
ohmlab cluster add <name> --cluster-context <context>
ohmlab cluster remove <name>

# Optional Sops helpers: decrypt every *.enc.yaml under argo-cd/ to
# *.dec.yaml, or encrypt them back, never truncating a good file.
ohmlab sops decrypt
ohmlab sops encrypt
```

`ohmlab check` uses the in-cluster ServiceAccount when available and falls
back to `$KUBECONFIG` / `~/.kube/config` (static certs or token).

`ohmlab audit tls` loads the kubeconfig as kubectl does (exec plugins work). Metrics ports (named so, or on a Service named so, but not Loki's API port, which its chart names `http-metrics`) and DNS may stay plaintext, and so may the exceptions of the workspace file (below; `--config` for another), each with its reason:

```yaml
audit:
  tls:
    exceptions:
    - namespace: homepage
      service: homepage
      ports: [3000]   # every port of the Service when left out
      reason: Homepage serves HTTP only
```

An exception that allows nothing any more, such as one whose port speaks TLS now, is reported as stale. The command needs to list Services and EndpointSlices, to read `kube-system/cilium-config` (it reports whether Cilium encrypts the traffic between nodes) and to create `pods/portforward`.

`ohmlab kubeconfig` fetches `/etc/rancher/k3s/k3s.yaml` from the first master with `ansible --become` (adding the inventory's `group_vars/vault.yml` when it exists), into a temporary directory it removes afterwards. It merges the cluster, the user and a context, all called `--name`, into the file kubectl writes (`--kubeconfig`, else the one kubectl picks from `$KUBECONFIG`, else `~/.kube/config`), with the server set to the inventory's first `gateway` host on 6443, else its first master. An existing file is copied to `<file>.bak` first and keeps its current context. A context of that name that leads to another server is replaced only after a yes (`--yes` gives it). Ansible reads the product's `ansible/ansible.cfg`. The vault password file is the `vaultPasswordFile` setting (below), else the workspace's `ansible/.vault_password`. Ansible gets it through `ANSIBLE_VAULT_PASSWORD_FILE`, in place of the one `ansible.cfg` names.

`ohmlab bootstrap` installs an instance's `ohmlab` chart as its self-managed Application then runs it, through `helm` (Helm 4). It acts on the workspace's context (`contextName`, below), never on whichever context is current, and shows it with its server before asking. The chart is the published one the instance's `ohmlab` entry pins in `core.yaml` (its `catalog` and `targetRevision`), else the entry's `chartPath` (`charts/ohmlab` by default) in the product checkout, or the directory `--chart` names. The release name and namespace come from the entry too (`ohmlab` in `argocd-system` by default). On an empty cluster it installs the Gateway API CRDs (experimental channel), then Argo CD alone, then the chart without what needs VSO or cert-manager: its Vault objects and Argo CD's own certificates, which its Application adds once the core apps have installed both. Until then `argocd-server` serves a self-signed certificate. That Application stops retrying after a while, like every other: if they take longer to arrive, sync it once by hand ([What the apps expect from each other](03-installation.md#what-the-apps-expect-from-each-other)). On a cluster already bootstrapped it upgrades the release. The Argo CD admin password comes from `--admin-password-file` (`-` reads it from standard input, which then needs `--yes`) or `ARGOCD_ADMIN_PASSWORD`. It reaches Helm as a bcrypt hash in a file only you can read, removed afterwards, from the first phase on, so Argo CD generates none. Without either, an installed Argo CD keeps the password it holds (Helm would otherwise drop it), and a new one generates one, which the command prints on a terminal only. `--dry-run` prints the plan and the helm commands, and changes nothing.

`ohmlab argocd password` prints the password Argo CD generated, from `argocd-initial-admin-secret` in the bootstrap release's namespace (`--namespace`, `argocd-system` by default), and nothing else, so it pipes. It uses the workspace's context too. Argo CD keeps that Secret until it is deleted, which is due once the password is changed.

`ohmlab provision` runs the product's playbook (`ansible/install.yml` of the product checkout, or `--playbook`) on the hosts of the workspace's inventory, with the product's `ansible/ansible.cfg` and the workspace's vault password file, and asks first (`--yes` answers). `--tags` picks the plays (`all` by default, which leaves out the ones tagged `never`; `never` selects them all, `k3s-destroy` included, so it asks for the word `yes` too), `--update` installs the playbook's collections first, and the arguments after `--` go to `ansible-playbook` as they are (`--limit`, `--check`, `-v`). One play runs on the workstation: `k3s-users`, which creates the inventory's `adminUsers` on the cluster. It gets a kubeconfig holding only the workspace's context (`contextName`, below), never whichever context is current, in a temporary directory removed afterwards. Without that context, it gets none and reaches no cluster: fetch it with `ohmlab kubeconfig`, then run `ohmlab provision --tags k3s-users`. `ohmlab provision destroy` runs `k3s-destroy`, which removes k3s, its data and `/var/lib/rancher` from every node, once you type `yes`. `ohmlab provision upgrade-os` runs `os-upgrade`: the packages of every host, one host at a time, rebooting those that need it, each cluster node checked, drained and waited for first (`-- --check` for a dry run). `--dry-run` prints the commands and runs nothing.

`ohmlab storage break-glass` prints the break-glass bundle of a cluster ([10-object-storage.md](10-object-storage.md#break-glass-bundle)) as YAML, to stdout or, with `--output`, to a new file only you can read. It reads `vault-operator-system/vault-unseal-keys` and every ConfigMap labelled `ohmlab.fr/replica=true` with the two Secrets it names, through the kubeconfig as kubectl does (`--kubeconfig`, `--context`). The k3s token comes from `--k3s-token-file`; a cluster that is not self-hosted k3s passes `--no-k3s`. A missing piece fails and names the object and key, never a value.

`ohmlab sops decrypt` and `ohmlab sops encrypt`, for instances that commit Sops-encrypted manifests, convert every `*.enc.yaml` under the workspace's `argo-cd/` (`--dir` for another place) to `*.dec.yaml`, and back. sops writes to a hidden temporary file that replaces the target only once it succeeded, so a missing key never truncates a good file, and an empty `*.dec.yaml` is never encrypted. `.gitignore` must cover `*.dec.yaml`: a decrypted file that git does not ignore gets a warning.

### Remote clusters

`ohmlab cluster add <name> --cluster-context <context>` makes a cluster one the hub deploys to through an agent, which calls the hub with a certificate of its own. The name is the one Git gives the cluster everywhere: `clusters` in the hub's `ohmlab` values, `spokeClusters` in its `vault-operator` values, `destination.name` in the instances. The hub is the workspace's context (`contextName`, below) and its instance the only one that runs the `ohmlab` app, or `--instance`. The command:

1. compares the instances repository with the cluster. It prints what is missing, file by file, the cluster's public keys filled in, and stops there: commit it, let the hub sync, run the command again. It edits no file. A cluster that signs with other keys than those Git pins is refused, so a wrong context cannot take another cluster's name.
2. waits for the hub to have what Git declares, and refuses an agent of another version than the hub's principal.
3. checks from a pod of the cluster that the principal and the hub's Vault answer.
4. gets a certificate of one day from the hub's Vault with the cluster's own login, the one the Vault Secrets Operator uses there later, and installs the agent with `helm` (Helm 4): the chart and values of the instance's `argocd-agent` entry, or those of `--chart` and `--values`. An instance whose values are not in the repository needs `--values`.
5. waits for the agent, for the Applications the hub sends, and for the operator to take the certificate over: it renews it from then on.

Run it again to repair a cluster: an agent that works is left as it is, and one whose certificate ran out or was blocked, or whose cluster was built again, gets a new one. Each wait ends after `--timeout` (15 minutes), and says what is missing.

`ohmlab cluster remove <name>` ends a cluster's access. Deleting it from Git is not enough, as Vault's configuration only adds: the cluster would still log in and renew its certificate. The command deletes its login, role and policy from the hub's Vault, and the logins of the instances it runs, unless Git still lists the cluster in `spokeClusters` without `agent: true`, as after a return to a fixed token. It blocks every certificate Vault has issued to it, ends the logins made with them, and prints what to delete from Git. It names the logins of instances that no cluster of Git has, for you to delete if they were this cluster's. What the cluster has already read it may have kept: if you no longer trust it, replace the secrets of its instances and the passwords of the Git repositories the hub gave it. For that the hub's principal restarts with another signing key: the other clusters' agents are back within a minute or two, and what runs there does not notice. It needs no access to the cluster and changes nothing there: what runs goes on running. While the hub still declares the cluster it cuts it off all the same, and exits non-zero: delete it from Git, let the hub sync, and run it once more. It asks for the cluster's name (`--yes` gives it).

### Replacing secrets after a leak

`ohmlab rotate` replaces the secrets that open the platform. Name the items, or say what leaked with `--exposed`, which works out what to replace and ends by listing what is still exposed, with a non-zero exit until that list is empty:

| `--exposed` | Replaces | Left to do by hand |
| --- | --- | --- |
| `cloud-key` | `cloud-key` | |
| `vault-root` | `vault-root` | every value stored in Vault, which the token could read |
| `unseal-keys` | `unseal-keys` | nothing, but the snapshots taken before still open with the old keys |
| `bundle` | `cloud-key`, `vault-root`, `unseal-keys`, `k3s-token`, `replica-passwords` | every Kubernetes Secret and the cluster CA, which the etcd snapshots on the replica hold |
| `k3s-token` | `k3s-token` | the cluster CA: the token gives its key to whoever asks a server |
| `remote-cluster` | `agent-certificates` | the cluster's login to the hub's Vault, which `ohmlab cluster remove <name>` ends, every secret of its instances, and the passwords of the Git repositories the hub gives it |
| `kubeconfig` | | the cluster CA, or the role bindings of a kubeconfig the `k3s/users` role made |

On a hub whose [remote clusters](#remote-clusters) go through an agent, `vault-root` and `bundle` replace `agent-certificates` too, since Vault signs those certificates. Their CA is then left: whoever held the root token could sign with it what Vault does not list, and no command replaces it yet.

- `cloud-key` is the key of each store's [cloud replica](10-object-storage.md#cloud-replica). You delete the leaked one at the provider, make another and type it, which needs a terminal whatever `--yes` says. The command writes it to Vault, has the cluster read it, and runs a copy with it. When that copy fails, run the item again: it offers to try the same key once more, or to type another.
- `vault-root` makes a new root token, stores it, then revokes the old one and every token made with it. Other root tokens are listed and left alone.
- `unseal-keys` makes new unseal keys, stores them, then rotates the key Vault encrypts new data with.
- `agent-certificates` gives each remote cluster a new certificate, on the cluster itself and on the hub, then has the hub refuse every other one its Vault ever issued to that cluster, the ones nobody noticed included. The key that signs the agents' logins changes too, so that nothing made with the old certificates is left: the hub's principal restarts, once whatever the number of clusters, and every agent is back within a minute or two. Nothing restarts on the clusters, and the command waits until each agent stays connected. Each cluster needs its kubeconfig context: `--cluster-context <cluster>=<context>`, once per cluster, or the context alone when there is one to do. `--cluster <name>` does that one only. With `--block-only`, a cluster without a context is cut off from the hub alone, until `ohmlab cluster add <name>`. It can still ask Vault for a certificate, which its operator does before the old one runs out: `ohmlab cluster remove <name>` ends that too.
- `k3s-token` makes a new token for servers and agents to join the cluster with, gives it to every node, then restarts k3s on each, servers first, one node at a time. Pods keep running. Do it in the daytime: the API answers from the other servers meanwhile, and a cluster with a single server has none for a minute. It does nothing on a cluster that is not k3s.
- `replica-passwords` makes new passwords for each store's cloud replica. They cannot read what is already there, so the command copies everything again under a prefix of its own, `<instance>-<date>`, then [deletes the old copy](10-object-storage.md#new-passwords). That takes as long as the first copy did, hours for a large store.

It works from the kubeconfig, through a port-forward to Vault, on a cluster whose Vault bank-vaults unseals from the Secret `vault-operator-system/vault-unseal-keys`. `agent-certificates` also needs the remote clusters' contexts, and `k3s-token` the machines, since no API replaces that token: it runs the product's playbook (tag `k3s-rotate-token`) as `ohmlab provision` does, with `ansible-playbook`, [the workspace's](#the-workspace-file) `product`, `inventory` and `vaultPasswordFile`, and SSH to every node of the inventory. Without them, name the other items: the command says how. It checks everything before it changes anything, prints no value, and asks for the word `rotate` (`--yes` gives it). `--dry-run` stops at the plan.

What it replaces, but `agent-certificates`, is in the [break-glass bundle](10-object-storage.md#break-glass-bundle), so it writes a new one to `--bundle`, a new file only you can read: store it in the password manager, then delete the file. The k3s token comes from `--k3s-token-file`, else from the inventory's `group_vars/.k3sToken`; a cluster that is not self-hosted k3s passes `--no-k3s`. The command asks a server whether it still takes that token, and stops when it does not: `ohmlab provision --tags k3s-masters` fetches the one in use. It cannot ask through a proxy, such as Teleport, and says so. Keep the old bundle for 60 days: older backups open with what it holds.

A run that fails, or that you stop, ends or undoes the step it is in, and `ohmlab rotate --resume` does the rest. The names of the items, never their values, are recorded in `ohmlab/rotate-<context>-<cluster>.json` in your user configuration folder until a new bundle holds everything that changed: when only that failed, `--resume` writes it. A remote cluster that could not be done does not hold back the others, and `--resume` does the ones left, given their contexts again. When a killed run left an attempt open on Vault, the next one offers to cancel it.

If a run dies while it replaces the unseal keys, Vault may already want the new ones while bank-vaults still reads the old ones. Restart no Vault pod then, and run `ohmlab rotate --resume`: it asks Vault which keys it takes, and settles that before anything else. If Vault is sealed by then, the new keys are in the Secret, as `next-vault-unseal-<n>`. Unseal each Vault pod with three of them, then resume:

```sh
# Print one staged key (n from 0), then type it at the prompt of the second command
kubectl -n vault-operator-system get secret vault-unseal-keys -o go-template='{{index .data "next-vault-unseal-0" | base64decode}}{{"\n"}}'
kubectl -n vault-operator-system exec -it vault-0 -c vault -- vault operator unseal
```

If the play of `k3s-token` stops, after a node that did not come back for example, repair that node and run `ohmlab rotate --resume`: it goes on from there with the same token. Do not restart k3s by hand in between. A server that starts with the replaced token stops there, and the play is what brings it back. The play refuses to start, and changes nothing, while a node cannot be reached, is not ready, or is in the cluster and not in the inventory. Take one that is dead for good out of both (`kubectl delete node <node>`). It takes a snapshot of etcd first, `before-token-rotation`, which opens with the old token, and deletes it at the end.

### The workspace file

Run from an instance repository, the workstation commands take their settings from its `ohmlab.yaml`, the nearest one from the current directory up to the repository root. A flag wins over the environment variable `run.sh` read, which wins over the file, which wins over the default. Paths in the file are relative to it; the defaults are relative to the workspace (the file's directory, else the repository root).

| Key | Flag | Environment | Default |
| --- | --- | --- | --- |
| `product` | `--product` | | the workspace |
| `instances` | `--instances` | | `argo-cd/instances` |
| `instance` | `--instance` | | the only folder there with an `instance.yaml` and no leading `_` |
| `inventory` | `--inventory` | `ANSIBLE_INVENTORY` | `ansible/inventory` |
| `vaultPasswordFile` | `--vault-password-file` | `ANSIBLE_VAULT_PASSWORD_FILE` | `ansible/.vault_password` when it exists (`ohmlab kubeconfig`, `ohmlab provision` and `ohmlab rotate k3s-token` need one) |
| `contextName` | `--name` (`ohmlab kubeconfig`), `--context` (`ohmlab bootstrap`, `ohmlab argocd password`, `ohmlab provision`, `ohmlab cluster`) | `KUBE_CONTEXT_NAME` | `ohmlab` |

```yaml
# ohmlab.yaml at the root of an instance repository
product: ../ohmlab
inventory: ansible/inventory
contextName: mylab
```

## Network

```sh
# Find ips on local subnet
sudo nmap -sN 192.168.1.1/24

# Traefik dashboard (never exposed publicly)
kubectl -n traefik port-forward deploy/traefik 8080:8080
# → http://localhost:8080/dashboard/

# Test a hostname against one node, bypassing DNS
curl -vk --resolve <host>:8443:<node-ip> https://<host>:8443/
```

## Disk

```sh
# List disks
lsblk -f

# umount /dev/sda1
sudo wipefs -a /dev/sda

# use ext4 filesystem for /dev/sda
sudo mkfs.ext4 /dev/sda

# mount volume
sudo mkdir /storage01
sudo mount /dev/sda /storage01

VAR_UUID=$(lsblk -n -o UUID /dev/sda)
sudo su -c "echo 'UUID=$VAR_UUID  /storage01  ext4  defaults,nofail,x-systemd.before=k3s.service  0  2' >> /etc/fstab"
```

## System

```sh
# Restart host
sudo reboot
```

## Secrets

```sh
# Generate strong secret with openssl
openssl rand -base64 36
```

## Kubernetes

```sh
# Get pod by node
kubectl get pods --all-namespaces -o wide --field-selector spec.nodeName=<node>

# Get node labels
kubectl get nodes --show-labels

# Create and apply secret from file
kubectl create secret -n <namespace> generic <secret_name> \
  --from-file=<file_name>.yaml \
  --dry-run=client \
  -o yaml \
  | kubectl apply -f -

# Read secret
kubectl -n <namespace> get secret <secret_name> -o jsonpath="{.data.<data_field>}" | base64 --decode

# Forward port
kubectl port-forward -n <namespace> svc/<service_name> <host_port>:<service_port>
kubectl port-forward -n <namespace> pod/<pod_name> <host_port>:<pod_port>
```

## RustFS

```sh
# Generate S3 format secret key (Ruby)
SecureRandom.urlsafe_base64(30)

# Use the AWS CLI against the RustFS S3 endpoint
aws --endpoint-url https://s3.domain.com \
  --profile mylab \
  s3 ls
```

## Local registry

```sh
# Login to registry
docker login <registry_domain>

# List images in a registry
curl -X GET https://<registry_domain>/v2/_catalog

# Push image to registry
docker tag <image_name>:<image_tag> <registry_domain>/<image_name>:<image_tag>
docker push <registry_domain>/<image_name>:<image_tag>

# You can now pull the image
docker pull <registry_domain>/<image_name>:<image_tag>

# ---
# Build multiarch images
docker login <registry_domain>

## Create buildx namespace
docker buildx create --use --name <buildx_namespace>

## Inspect buildx namespace
docker buildx inspect --bootstrap <buildx_namespace>

## Upload image to private registry specifying options (e.g platform linux/arm64)
docker buildx build \
  --platform linux/arm64,linux/amd64 \
  --tag <registry_domain>/<image_name>:<image_tag> \
  --push \
  <dockerfile_folder>
```
