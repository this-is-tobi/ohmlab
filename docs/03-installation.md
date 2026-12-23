# Installation

The installation is performed in two phases:
1. **Infrastructure** deployment with [Ansible](https://www.ansible.com/) for gateway and K3s cluster setup
2. **Applications** deployment with [ArgoCD](https://argo-cd.readthedocs.io/) following a GitOps approach

> [!TIP]
> **Already have a cluster?** Phase 1 is optional. If you run managed Kubernetes (EKS/GKE/AKS/DOKS/...) or any existing cluster, skip straight to [Applications (GitOps)](#applications-gitops) — the `argo-cd/` tree only needs a working kubeconfig and does not depend on Ansible, K3s, or the gateway host. See [Using an existing cluster](#using-an-existing-cluster) for what to adjust.

## Prerequisites

Following tools need to be installed on the computer running the deployment:
- [ansible](https://ansible.com) *- infrastructure as code software tools.*
- [age](https://github.com/FiloSottile/age) *- simple, modern and secure encryption tool (only for the optional Sops secrets).*
- [helm](https://helm.sh/) *- Kubernetes package manager.*
- [htpasswd](https://httpd.apache.org/docs/current/programs/htpasswd.html) *- bcrypt password hashing (apache2-utils on Linux, ships with macOS).*
- [kubectl](https://kubernetes.io/docs/reference/kubectl/) *- Kubernetes command-line tool.*
- [sops](https://github.com/getsops/sops) *- simple and flexible tool for managing secrets (only for the optional Sops secrets).*
- [sshpass](https://sourceforge.net/projects/sshpass) *- non-interactive ssh password auth.*
- [yq](https://github.com/mikefarah/yq) *- portable command-line YAML, JSON, XML, CSV, TOML and properties processor.*

```sh
# Clone the repository
git clone --depth 1 https://github.com/this-is-tobi/ohmlab.git && cd ./ohmlab && rm -rf ./.git

# Copy inventory example to inventory
cp -R ./ansible/inventory-example ./ansible/inventory
```

### Ansible Vault

Sensitive values (passwords, tokens, certificates) are stored in `ansible/inventory/group_vars/vault.yml` and encrypted at rest with [ansible-vault](https://docs.ansible.com/ansible/latest/vault_guide/index.html).

1. Create a vault password file (never committed — already in `.gitignore`):

```sh
# Generate a strong random password
openssl rand -base64 32 > ./ansible/.vault_password
```

2. Fill in the secrets in `ansible/inventory/group_vars/vault.yml`:

```yaml
vault_ansible_password: <ssh-password>
vault_pihole_password: "" # auto-generated if empty
vault_wireguard_password: "" # auto-generated if empty
vault_k3s_token: "" # leave empty: read from the first master, and kept in group_vars/.k3sToken
vault_k3s_ca_data: "" # populated during cluster bootstrap
```

3. Encrypt the vault file:

```sh
cd ansible && ansible-vault encrypt inventory/group_vars/vault.yml
```

> **Notes**:
>
> *To edit secrets later: `ansible-vault edit inventory/group_vars/vault.yml`*
>
> *Auto-generated values are created once and persisted in gitignored files next to the inventory — `inventory/group_vars/.pihole_password`, `.wireguard_password` (by the gateway roles) and `.pi_password` (by `scripts/setup-pi.sh`) — and reused on later runs. Copy them into the vault when you want them under version control.*
>
> *The vault password file path is configured in `ansible.cfg` (`vault_password_file = .vault_password`).*

> __*Notes*__:
>
> *PiHole and Wireguard installation can be ignored by setting `enabled: false` in [gateway group_vars](../ansible/inventory-example/group_vars/gateway.yml).*

## Settings

### Infrastructure

Update the [hosts file](../ansible/inventory-example/hosts.yml) and [group_vars files](../ansible/inventory-example/group_vars/) to provide the appropriate infrastructure settings.

All sensitive values are indirected through `vault_*` variables in `group_vars/vault.yml` (see [Ansible Vault](#ansible-vault) above). Non-secret settings are in `all.yml`, `gateway.yml` and `k3s.yml`.

To create admin access to the machines, provide admin user information in `group_vars/all.yml` (`adminUsers`). Each entry creates:
- a **dedicated OS account** on every host with the given `sshPubKey` in its own `authorized_keys` (attributable logins — keys are never appended to the shared `ansible_user` account), plus optional passwordless sudo with `sudo: true`;
- a **Kubernetes user** (x509 client certificate + kubeconfig) with the RBAC tier set by `role`: `namespace-admin` (default — a personal namespace with full rights inside it), `cluster-admin`, or `view`.

`state: absent` removes the OS account, the SSH key and all Kubernetes RBAC. Note that the issued client certificate keeps *authenticating* until it expires (Kubernetes has no CRL) — deleting the bindings is what revokes *authorization*. Certificates are valid one year and re-issued automatically when a run finds them within 30 days of expiry.

### Applications (GitOps)

Applications are managed by a **two-level** ApplicationSet hierarchy:

1. The root `manager` ApplicationSet (shipped by `ohmlab`) discovers every folder under [./argo-cd/instances/](../argo-cd/instances/) and emits one Application per instance pointing at the [./argo-cd/apps/instance-manager](../argo-cd/apps/instance-manager) chart.
2. That chart in turn renders **two child ApplicationSets per instance** — `core-<instance>` and `tenant-<instance>` — that fan out into the actual leaf Applications. With object storage declared, a third per tier, `storage-<tier>-<instance>`, renders the apps' claims ([10-object-storage.md](10-object-storage.md)).

Configuration is split per instance and per scope:

| Path                                                                                                             | Purpose                                                                                                       |
| ---------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------- |
| [./argo-cd/instances/\<instance\>/instance.yaml](../argo-cd/instances/_example/instance.yaml)                     | Per-instance metadata: cluster destination, env, repos, AppProject bindings, object storage.                                  |
| [./argo-cd/instances/\<instance\>/core.yaml](../argo-cd/instances/_example/core.yaml)                             | Core tier app catalog (platform/infra/identity/observability/security).                                       |
| [./argo-cd/instances/\<instance\>/tenant.yaml](../argo-cd/instances/_example/tenant.yaml)                         | Tenant tier app catalog (user-facing services).                                                               |
| [./argo-cd/instances/\<instance\>/values/core/\<app\>.yaml](../argo-cd/instances/_example/values/core/)           | Per-instance Helm values for each core app.                                                                   |
| [./argo-cd/instances/\<instance\>/values/tenant/\<app\>.yaml](../argo-cd/instances/_example/values/tenant/)       | Per-instance Helm values for each tenant app.                                                                 |
| [./argo-cd/instances/\<instance\>/values/core/ohmlab.yaml](../argo-cd/instances/_example/values/core/ohmlab.yaml) | Bootstrap values for core ArgoCD + the root `manager` AppSet + the `admin-core` / `admin-tenant` AppProjects. |
| [./argo-cd/apps/\<app\>/](../argo-cd/apps/)                                                                      | Helm chart catalog (chart sources only — values live in the trees above).                                     |

To enable or disable a service for an instance, edit the matching `core.yaml` or `tenant.yaml` and flip the `"enabled"` field on the relevant entry.

Per-app overrides supported in the JSON catalogues (all optional):

| Field                | Default                                                  | Use case                                                                   |
| -------------------- | -------------------------------------------------------- | -------------------------------------------------------------------------- |
| `chart`              | same as `app`                                            | Use a different chart directory under `argo-cd/apps/`.                     |
| `chartPath`          | `argo-cd/apps/<chart>`                                   | Point at a chart **outside** `argo-cd/apps/` (e.g. self-managed `ohmlab`). |
| `catalog`            | `defaultCatalog`, else `git` (the repository of the instance) | Take the chart from another catalog, see [Catalogs](#catalogs) and [Charts from a registry](#charts-from-a-registry). |
| `releaseName`        | same as `app`                                            | Adopt an existing helm release for self-management.                        |
| `namespace`          | `<prefix><app><suffix>`                                  | Pin to an explicit namespace (e.g. `argocd-system`).                       |
| `destination.server` | `instance.yaml.destination.server`                       | Target a different cluster (multi-cluster).                                |
| `valuesPath`         | `argo-cd/instances/<instance>/values/<scope>/<app>.yaml` | Point to a non-conventional values file.                                   |
| `targetRevision`     | the version of its catalog, else `instance.yaml.targetRevision` | Pin the app to a git revision, to another catalog version, or to a chart version with a registry catalog. |
| `syncWave`           | required                                                 | ArgoCD sync ordering.                                                      |

#### Catalogs

Where the charts come from is the instance's choice, declared once in `instance.yaml`. Without any setting every chart is the folder `argo-cd/apps/<chart>` of `repoURL` at `targetRevision`, the catalog named `git`. A bundle catalog gives the same folder from another repository (git, or an `oci://` artifact holding the same layout) at one version, so an instance runs one tested set of charts and moves all of them by changing one line:

```yaml
# argo-cd/instances/<instance>/instance.yaml
catalogs:
  release:
    repoURL: https://github.com/this-is-tobi/ohmlab.git
    version: v0.1.0
defaultCatalog: release # every entry without `catalog:` comes from it

# argo-cd/instances/<instance>/core.yaml
- app: gitea              # runs `release` at v0.1.0
- app: kyverno
  targetRevision: v0.0.9  # this app stays on an older version
- app: my-own-app
  catalog: git            # a chart of the instance repository, as without a default
```

- `catalogs.git` is reserved. `defaultCatalog` must be declared under `catalogs` (or be `git`), and a bundle needs a `repoURL`: the manager chart refuses to render otherwise, instead of Applications quietly coming from somewhere else.
- A bundle without `version` leaves the revision to each entry's `targetRevision`; an entry with neither gets an invalid revision, so nothing resolves by accident. A catalog name that is not declared gives the Application no repository.
- The AppProject of the tier must list the repository of every catalog in `sourceRepos`, spelled exactly like the catalog (with the `oci://` scheme for an artifact).
- The `ohmlab` entry that `./run.sh -b` installs needs a registry catalog (below): helm installs a chart, not a bundle.
- `scripts/build-catalog.sh <dir>` builds the bundle from a checkout, for a fork or a local test: one `catalog.tar.gz` with the charts of `argo-cd/apps` and their dependencies vendored (so Argo CD needs no access to any upstream chart repository), the `ohmlab` chart and the example instance, from the files git tracks only. Push it as a single-layer OCI artifact (`crane append --oci-empty-base -f catalog.tar.gz -t <registry>/<repo>:<version>`) and declare that repository as a catalog.
- The catalog released from this repository is `oci://ghcr.io/this-is-tobi/ohmlab/catalog`, one version per release of `argo-cd/apps` (OCI tag `X.Y.Z`, git tag `catalog-vX.Y.Z`). A release PR collects the conventional commits that touched `argo-cd/apps`, Renovate's chart bumps included (they are `fix(deps)`, or `feat(deps)` for a major); merging it publishes the bundle, signs it, attaches a build provenance and then checks the published digest the way an adopter would (`scripts/ci/verify-catalog.sh`: anonymous pull, signature, provenance, every chart rendered from the bundle alone). Check a version before you pin it:

```sh
cosign verify ghcr.io/this-is-tobi/ohmlab/catalog:<version> \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --certificate-identity-regexp '^https://github\.com/this-is-tobi/github-workflows/\.github/workflows/attest-docker\.yml@refs/tags/v[0-9]+(\.[0-9]+)*$'
```

#### Charts from a registry

By default every chart is a directory of the git repository. An entry can instead take a published Helm chart from an OCI registry: declare the registry once in `instance.yaml`, then point the entry at it.

```yaml
# argo-cd/instances/<instance>/instance.yaml
catalogs:
  ohmlab: ghcr.io/this-is-tobi/charts # registry path, no oci:// scheme

# argo-cd/instances/<instance>/core.yaml
- app: ohmlab
  enabled: "true"
  catalog: ohmlab
  targetRevision: 0.1.3 # chart version, required
  releaseName: ohmlab
  namespace: argocd-system
  syncWave: -10
```

The chart name is the entry's `chart` (default: the app name) and the values still come from the instance values tree, so nothing else changes. A few rules keep this safe:

- `targetRevision` is the exact chart version and has no default. An entry without it, or with a version range, is not pinned: leave a range out, since a registry tag can be re-pushed. The Application of an entry that omits it reports an invalid revision and no other app is affected.
- A `catalog` name that is not declared in `instance.yaml` gives that Application no repository, so it is invalid instead of falling back to git.
- The AppProject of the tier must list the registry path in `sourceRepos` (`projects.<tier>.sourceRepos` in the `ohmlab` values), spelled exactly like the catalog entry.
- The manager chart reads `catalogs` from `instance.yaml` while the ApplicationSet reads the entries from `core.yaml` / `tenant.yaml`, on separate refreshes. An entry added in the same commit as its catalog can therefore show `Unknown` (invalid, nothing deployed or removed) for a few minutes until both have caught up. Declaring the catalog in an earlier change avoids it.
- The `ohmlab` pin of an instance is bumped by Renovate (`renovate.json` watches the registry): merging its pull request is what updates the self-managed Argo CD.

#### Names

What belongs to an instance is named after it, so that a resource tells which instance it serves: its Vault KV mount, its Keycloak realm and the name that realm shows, and its Gateway (one name for every Gateway implementation, the parent of every route). The manager derives them from the instance's name, `instance.name`, which the root manager sets to the name of the instance's folder:

| Name                       | Derived from `instance.name: mylab` | Used for                                                         |
| -------------------------- | ----------------------------------- | ---------------------------------------------------------------- |
| `vaultMount`               | `mylab`                             | KV v2 mount of the tenant tier's secrets                         |
| `keycloakRealm`            | `mylab`                             | Keycloak realm of the tenant apps                                |
| `keycloakRealmDisplayName` | `Mylab`                             | realm name on the Keycloak pages                                 |
| `gateway`                  | `mylab-gateway`                     | Gateway, and the default parent of every route                   |

What belongs to the ohmlab system keeps the `ohmlab` name whatever the instance, and the line follows the tiers. The core tier's secrets are in the system KV mount, `ohmlab` (`systemMount` in the `vault-operator` values); the tenant tier's are in the instance's mount. Each app's policy grants `<system mount>/data/platforms/+/core/<app>` and `<instance mount>/data/platforms/+/tenant/<app>`, the `vault-operator` chart creates both mounts, and the ohmlab controller's policy covers both. An instance whose core secrets are still in its own mount sets `systemMount` to that mount's name until they are copied. Keycloak follows the same line: the core apps sign in through the system realm, `ohmlab` (shown as `Ohmlab`), and the tenant apps through the instance's realm. The `keycloak` chart imports both (`realms` in its values, one file per realm, named after it); two realms with one name are one realm, which holds both tiers' clients.

These names are hard to change on a running cluster: a new mount starts empty, a renamed Gateway is recreated with its address and certificates, a new realm has no users. A cluster whose resources carry other names pins them in `instance.yaml`, each key on its own; the others stay derived:

```yaml
# argo-cd/instances/<instance>/instance.yaml
names:
  vaultMount: secrets
  keycloakRealmDisplayName: My lab
```

- Every Application of the instance gets the four names as Helm parameters, `global.ohmlab.names.<key>`. A chart takes its own explicit value first (for example `gateway.gatewayName` in an app's values), then the instance's name. A chart rendered without a manager falls back to the ohmlab names (`ohmlab`, `Ohmlab`, `ohmlab-gateway`).
- The folder name has to be a lowercase DNS label of at most 55 characters, so that `<name>-gateway` is a valid Gateway name.
- The manager chart refuses to render, instead of leaving a broken or derived name in place, on a key the product does not read, an empty name, a name with quotes, backslashes, braces or control characters, a Gateway that is not a DNS label, a realm or KV mount with characters Keycloak or Vault would not take, and a name those servers keep for themselves: the realm `master` (Keycloak's administration) and the mounts `sys`, `auth`, `identity` and `cubbyhole` (Vault's).
- Every pull request of this repository renders the reference deployment with the charts before and after the change, and fails on any object that would be deleted or renamed. A removal the change means is acknowledged by a trailer of one of its commits, `Removes: <app>: <object>` in the form the check reports it (for example `Removes: homelab/core/trust-manager: Role/vault-operator-system/trust-manager`); any other removal still fails.

> **`syncWave` semantics**: on an AppSet-generated Application, the sync-wave annotation alone orders **nothing** — apps sync in parallel and converge by retry. To actually enforce the ordering, enable progressive sync (`progressiveSync.enabled: true` in the `instance-manager` chart values); it maps waves onto ApplicationSet `RollingSync` steps. Requires the alpha `ApplicationSetProgressiveSyncs` feature gate, which the `ohmlab` chart enables on the core ArgoCD. It also turns automated sync off on the generated Applications: the ApplicationSet controller syncs an app again only when its revision changes, so drift at the same commit (a hand edit, a chart that renders more once a CRD exists) waits for the next commit or a manual sync. Turn it on once the core apps are installed, not on a new cluster: a step starts only when the one before it is healthy, so a first step that needs the CRDs of a later one (`ohmlab`, with its Vault objects or a certificate) blocks them all.

#### Your network

The charts carry no network of their own. An instance sets its own ranges and addresses, and a chart that needs one stops rendering until it is set.

| Value | App | Required | What it is |
| --- | --- | --- | --- |
| `lanOnly.sourceRange` | traefik | yes | The source ranges the `lan-only` Middleware lets through: your LAN or VPN, and the pod range of in-cluster callers of a gated UI. |
| `lanOnly.sourceRange` | longhorn, cilium | with `gateway.enabled` | Their own copy of that Middleware; keep the three in sync. |
| `cilium.k8sServiceHost` | cilium | yes | The address the Cilium agents reach the Kubernetes API at: an API server VIP or a control-plane node. |
| `crowdsecBouncer.clientTrustedIPs` | traefik | no, empty | Ranges that bypass the CrowdSec bouncer entirely, e.g. your LAN, so that a false positive cannot lock you out of it. A range here escapes every CrowdSec decision. |
| `crowdsec.config.postoverflows.s01-whitelist.whitelist-local.yaml` | crowdsec | no | The ranges CrowdSec never bans. The chart's file lists the cluster's pod and service ranges; to trust your LAN too, set the whole file with your LAN added. |

The example instance uses documentation addresses (`192.0.2.0/24`, `192.0.2.10`, RFC 5737), which match no real network: replace them.

### What the apps expect from each other

Waves are not enforced by default (see the `syncWave` semantics above), so an app whose chart ships objects of another app's CRDs fails its first sync and converges once that app is up, provided it is up within the retry window: a failed automated sync is retried ten times (about half an hour), each time from the latest commit, and then not again for the same one. An app still failed after that stays so until you sync it once by hand or push a new commit. While it retries, it keeps the chart version and the parameters it started with: to apply a new `targetRevision` at once, terminate the running operation (`argocd app terminate-op <app>`, or **Terminate** in the UI). When you enable a subset, enable the providers first:

| Needs                                                      | Provided by        | Used by                                                                                                                             |
| ---------------------------------------------------------- | ------------------ | ----------------------------------------------------------------------------------------------------------------------------------- |
| Vault Secrets Operator CRDs (`secrets.hashicorp.com`)      | `vault-operator`   | Almost every chart: its secrets are `vso.vaultStaticSecrets` entries, which read the KV mount and path the instance's manager gives (`global.ohmlab.vault`) |
| Prometheus Operator CRDs (`monitoring.coreos.com`)         | `prometheus-stack` | Charts that ship a ServiceMonitor, PodMonitor or PrometheusRule: switch their `monitoring` values off where you do not run it (`vault-operator` and `ohmlab-controller` leave theirs out by themselves when the CRDs are missing) |
| Gateway API CRDs                                           | `./run.sh -b`      | The routes of the apps exposed through a gateway                                                                                    |

Vault, delivered by the Vault Secrets Operator, is the only secret backend supported today. Other backends (External Secrets, ...) are planned: every chart declares its secrets in one place (`vso:`) so they can be swapped later.

The `_example` values render for every chart (CI checks it) and every secret they declare is readable with the Vault policies and roles of the chart defaults (CI checks that too), so only the hostnames and similar are yours to set. The Vault KV mounts are `ohmlab` for the core tier and one named after the instance for the tenant tier (`example` there, see [Names](#names)), both created by the `vault-operator` chart, whose policies follow them. The manager gives every app its tier's mount (`global.ohmlab.vault.mount`) and, with `instance.env`, the path prefix `platforms/<instance.env>/<tier>` (`global.ohmlab.vault.pathPrefix`), to which each chart adds its own segment (`platforms/production/tenant/gitea`): a secret sets its own `mount` or `path` only to read somewhere else. The example values run Argo CD with one replica of each component and no Redis HA, and Vault with one replica, so that they work on a single node; the chart defaults are highly available (three nodes or more), so drop those overrides there.

### Secrets Management

Secrets live in Vault, delivered by the Vault Secrets Operator (see [Secrets](05-services.md#secrets)). During setup every password, token and so on that can be generated is randomly generated and stored in Vault; the credentials that cannot be generated (a GitHub App, a webhook URL, S3 keys) are declared as empty placeholders and set by hand. Nothing secret is committed.

Each `vso.vaultStaticSecrets` entry copies only what its consumer needs into its Kubernetes Secret: its `destination.transformation` sets `excludeRaw: true` and `excludes: [".*"]` and lists the keys to build under `templates`. Without that, the Vault Secrets Operator also writes the whole Vault path (as `_raw`) into the Secret, so a pod that mounts one Secret of an app would receive every credential of that app, such as the database superuser. CI refuses an entry that leaves them out (`scripts/ci/check-vso-isolation.sh`).

#### Optional: Sops-encrypted manifests

The `sops` app ([sops-secrets-operator](https://github.com/isindir/sops-secrets-operator)) and the `./run.sh -d` / `-e` helpers are there for instances that prefer to commit encrypted Kubernetes manifests (a `SopsSecret` in the `templates/` of a chart) next to their values. This repository's own instance does not use them. Prefer Vault where you can: the operator creates Secrets in any namespace, so it holds a cluster-wide permission on Secrets.

1. Have the ohmlab controller generate the age key pair in Vault, by adding this entry to `ohmlab.vault.secrets` in the `vault-operator` values (the controller must be enabled, see [docs/08-controller.md](08-controller.md)), then enable the `sops` app in `core.yaml` (the example values of the app point at that path).

   ```yaml
   - path: ohmlab/platforms/production/core/sops
     data:
       secret: "<age:secret>"
       public: "<age:public>"
   ```

2. Create `.sops.yaml` at the root of the repository. The first `age` entry is the `public` key generated above, so the cluster can decrypt; add your own keys (age or PGP) so you can edit locally.

   ```yaml
   creation_rules:
   - path_regex: \.yaml$
     encrypted_regex: ^(data|stringData)$
     key_groups:
     - age:
       - <public key of the cluster>
       - <your own public key>
   ```

3. Write the manifests as `*.dec.yaml` (git-ignored) under `argo-cd/`, encrypt them with `./run.sh -e` and commit the `*.enc.yaml` files; `./run.sh -d` decrypts them back for editing.

## Deploy

### Infrastructure

Deploy gateway and K3s cluster using the Ansible playbook:

```sh
# Update Ansible collections and deploy infrastructure
./run.sh -p ./ansible/install.yml -u -k

# Or with specific tags
./run.sh -p ./ansible/install.yml -t gateway   # Deploy gateway only
./run.sh -p ./ansible/install.yml -t k3s       # Deploy K3s cluster only
```

The `-k` flag fetches the kubeconfig from the master node and merges it into your local kubeconfig.

### Applications (GitOps)

Once the infrastructure is ready, bootstrap the GitOps stack with a single command:

```sh
# Set kubectl context: the one `-k` added (named ohmlab by default), or your own
kubectl config use-context ohmlab

# Bootstrap (or upgrade) the mylab instance
./run.sh -b mylab
```

This installs the `ohmlab` Helm release in the `argocd-system` namespace, which contains:
- The **core ArgoCD** instance (engine; not user-facing).
- The root `manager` ApplicationSet (discovers every instance under `argo-cd/instances/*`).
- The `admin-core` and `admin-tenant` AppProjects.

The chart is the local [./charts/ohmlab](../charts/ohmlab), unless the `ohmlab` entry of the instance's `core.yaml` has a `catalog` (see [Charts from a registry](#charts-from-a-registry)): then the published chart at the exact version pinned there is installed, which is the chart the self-managed Application runs afterwards. A `catalog` that is not declared in `instance.yaml`, or a version that is not exact, stops the script before it touches the cluster.

The root manager then renders one `instance-<name>` Application per discovered folder. That Application points at the [./argo-cd/apps/instance-manager](../argo-cd/apps/instance-manager) chart, which produces two child ApplicationSets (`core-<name>` and `tenant-<name>`). The first sync wave (-10) reconciles `ohmlab` itself onto its chart — from git by default, or from a pinned registry version with `catalog` (see [Charts from a registry](#charts-from-a-registry)) — and the bootstrap release is then **self-managed**.

```mermaid
sequenceDiagram
    participant Op as Operator
    participant Helm
    participant Core as core ArgoCD<br/>(argocd-system)
    participant Git as Git repo
    participant K8s as Kubernetes
    Op->>Helm: ./run.sh -b mylab
    Helm->>K8s: install ohmlab release<br/>(ArgoCD + root manager AppSet + AppProjects)
    Core->>Git: discover argo-cd/instances/*/
    loop For each instance folder
        Core->>K8s: render Application instance-<name><br/>(via instance-manager chart)
        Core->>K8s: emit core-<name> & tenant-<name> AppSets
    end
    loop For each enabled app per scope
        Core->>Git: read app chart and values
        Core->>K8s: apply Application (sync-wave order)
    end
    Core->>Core: adopt ohmlab release<br/>(self-management)
```

> __*Notes*__:
>
> *Multiple tags can be passed as follows:* `./run.sh -p ./ansible/install.yml -t gateway,k3s`
>
> *First gateway init can take a long time to run because of OpenVPN key generation (5-10min).*
>
> *Bootstrap admin password: pass `ARGOCD_ADMIN_PASSWORD=mypass ./run.sh -b mylab` to set it explicitly. Without this var, the ArgoCD chart auto-generates a password and stores it in `argocd-initial-admin-secret`; the script prints it at the end of the run.*
>
> *OIDC for the core ArgoCD is intentionally disabled at bootstrap. Enable it in [argo-cd/instances/\<instance\>/values/core/ohmlab.yaml](../argo-cd/instances/_example/values/core/ohmlab.yaml) once Keycloak is ready (uncomment the `oidc.config` block and provide the client secret out-of-band).*
>
> *Once Vault is up, and again after a store's [cloud replica](10-object-storage.md#cloud-replica) first runs, store the break-glass bundle in your password manager: `ohmlab storage break-glass --context <context> --k3s-token-file ansible/inventory/group_vars/.k3sToken` ([break-glass bundle](10-object-storage.md#break-glass-bundle)). A rebuild from the replica needs it, and the cluster cannot keep it for itself.*

### Using an existing cluster

The GitOps layer (`argo-cd/`) is independent of how the cluster was created — it only needs a kubeconfig with cluster-admin. On managed Kubernetes (EKS/GKE/AKS/...) or any pre-existing cluster, skip the Ansible phase entirely and run `./run.sh -b <instance>` against your context.

Create your own instance folder — copy [argo-cd/instances/_example](../argo-cd/instances/_example) and see [Adding a new instance](#topologies). Points worth checking for a non-K3s cluster:

- **Storage** — `longhorn` assumes bare-metal disks. On a cloud provider, disable it and use the provider's own `StorageClass` (set it as default, or set `storageClass` explicitly on the apps that request one).
- **Ingress exposure** — the `traefik` app's Service is type `LoadBalancer`. A cloud provider assigns a real external IP automatically, so leave `spec.externalIPs` unset: that static list is for bare metal without an LB controller (see [Networking choices](./04-infrastructure.md#networking-choices)).
- **CNI** — managed clusters ship their own; leave the `cilium` app disabled. Read the CNI caveat at the top of any `templates/networkpolicy.yaml` before enabling `networkPolicy` — the rules were verified against Cilium and rely on three CNI-specific behaviours.
- **Pod/service CIDRs** — anything referencing `10.42.0.0/16` / `10.45.0.0/16` / `10.43.0.0/16` (NetworkPolicy `ipBlock` rules, crowdsec's `allowed_ranges` and its whitelist) must match your cluster's actual ranges, and so must the pod range in your `lanOnly.sourceRange` (see [Your network](#your-network)).
- **Node labels** — apps pinning workloads with `nodeSelector: {node-type: worker}` (CNPG databases, Vault) need that label to exist, or the selector removed.
- **Gateway-host services** — HAProxy, PiHole, WireGuard and the gateway CrowdSec engine are Ansible-managed Docker services on a separate host. They have no in-cluster equivalent; ignore them unless you replicate that setup.

## Destroy

It is possible to cleanly destroy the K3s cluster by running:

```sh
# Destroy cluster
./run.sh -p ./ansible/install.yml -t k3s-destroy
```

## Maintenance

### OS upgrades

Upgrade the packages of every managed host (K3s nodes and hosts outside the cluster), one host at a time, rebooting only the hosts that need it. The cluster keeps serving while a node is out: each node is checked, drained, upgraded, rebooted and waited for before the next one starts.

```sh
# Pre-flight: shows what would happen, changes nothing but the apt package index
ohmlab provision upgrade-os --yes -- --check

# The upgrade
ohmlab provision upgrade-os

# Same thing with the playbook runner
./run.sh -p ./ansible/install.yml -t os-upgrade
```

**Order.** Workers, then control-plane nodes, then the hosts outside the cluster. Every play runs one host at a time and the first failure stops the whole run.

**For each cluster node:**

1. The cluster is read through a control-plane host that is not the node itself, and the health gates below are checked. A failing gate stops the run before anything is touched.
2. A node with no package to upgrade and no reboot pending is left alone.
3. [CloudNativePG](https://cloudnative-pg.io) primaries running on the node are handed to an up-to-date replica with the operator's built-in switchover. A primary with no ready replica elsewhere stops the run.
4. [Longhorn](https://longhorn.io)'s replica replenishment wait is raised to `common_upgrade_replica_wait`, so a node that is out for the upgrade keeps its replicas instead of having full copies built elsewhere. A node that comes back without `/storage01` mounted stops the run. The previous value is kept on the setting and put back once the volumes are healthy; a run that stops before that leaves it raised, and a later run restores it. The node is then cordoned, marked with the annotation `ohmlab.fr/os-upgrade-cordon`, and drained **through eviction**: PodDisruptionBudgets are honored, pods with no controller are never deleted unless `common_upgrade_drain_force` is set.
5. The packages are upgraded (`apt dist-upgrade`, existing configuration files kept) and the node is rebooted when the system asks for it. A Raspberry Pi on the Debian kernel (the `kernel-upgrade` tag) first gets a hook that keeps `cgroup_disable=memory` out of its device tree, which package upgrades would otherwise bring back and leave k3s unable to start; the run refuses to reboot while it is still there.
6. The run waits for the node to be Ready and uncordons it, then waits for its DaemonSet pods and removes the annotation, then waits for the workloads that were fully available before the drain, the Longhorn volumes and the CloudNativePG clusters to be healthy again before it starts the next node. Pods that can only run on that node (local volumes, one replica per node) and the storage replicas it hosts only recover once it is schedulable again, and a DaemonSet pod can depend on one of them (a cluster DNS pinned to that node), which is why the node is uncordoned as soon as it is Ready. If it is not Ready within `common_upgrade_node_ready_timeout`, the run stops and the node stays cordoned. If its DaemonSet pods or the cluster do not recover within `common_upgrade_recovery_timeout`, the run stops with the node schedulable again.

**Debian kernel on a Raspberry Pi.** The Debian kernel package keeps installing newer kernels, but the firmware keeps booting the one `config.txt` names. When a newer one is installed, the same reboot that applies the other updates moves the host to it, after a test boot, and never leaves it without a kernel that boots:

1. The new kernel and its initramfs go in a second slot (`kernel8-deb-b.img`, `initramfs8-deb-b`) next to the running one, with a `tryboot.txt` that names them and a command line that reboots on a panic.
2. The host boots the Raspberry Pi kernel (`config.txt.rpi-backup`), the only one that can ask the firmware for a test boot, then reboots once with `reboot '0 tryboot'`: the firmware reads `tryboot.txt` for that boot only.
3. If the new kernel comes up (and `/storage01` is mounted, on hosts with a data disk), `config.txt` names it. If it does not, the firmware falls back to `config.txt`, the run puts the old kernel back and fails, and that version is not tried again: delete its line from `/var/lib/ohmlab/kernel-failed` to allow another try.

The old kernel stays in its slot, with the config that boots it (`config.txt.ohmlab-debian`), until the next refresh needs the room: copy that file over `config.txt` and reboot to go back to it by hand.

A node never joins the cluster on the Raspberry Pi kernel: a systemd drop-in lets `k3s` start only on a `+deb` kernel. A run that stops half way (the host unreachable, a lost connection) is undone or finished by the next one, which finds the state in `/var/lib/ohmlab/kernel-refresh` and does it first, before the health gates (a node left on the Raspberry Pi kernel is out of the cluster and would fail them). A kernel that hangs instead of panicking needs a power cycle: the host comes back on the Raspberry Pi kernel and the next run restores the old one.

A refresh is skipped, with a warning, and the upgrade goes on with the old kernel when: `config.txt` does not name exactly one Debian kernel and initramfs, or sets `cmdline=`; `config.txt.rpi-backup` or the Raspberry Pi kernel files it boots are missing; the new initramfs lacks a boot module (`genet`, `bcm2835`, `ext4`); or `/boot/firmware` lacks the room (about 60 MB, a 255 MB partition is enough). Only `+deb` kernels are managed. Set `common_kernel_upgrade_refresh: false` to turn it off.

**Hosts outside the cluster** (a gateway, for instance) are upgraded and rebooted too. The services they carry are unavailable while they reboot: the play waits for the system to be running and for the containers that ran before to run again, and it checks the cluster health first when it can reach one. Plan that outage.

**Health gates.** Checked before each node; skip one by name with `common_upgrade_skip_gates`.

| Gate                 | Passes when                                                                                                                                                       |
| -------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `nodes`              | Every other node is Ready and schedulable (a node this play cordoned may stay so), and the node being upgraded is Ready and not cordoned by someone else.        |
| `quorum`             | With three or more control-plane (etcd) nodes, a majority stays Ready without the node being upgraded. With one or two, a warning says the API goes away briefly. |
| `upgrade-controller` | No [system-upgrade-controller](https://github.com/rancher/system-upgrade-controller) plan is running (a K3s version upgrade in flight).                           |
| `storage`            | Every attached Longhorn volume is healthy. Skipped when Longhorn is not installed.                                                                                |
| `databases`          | Every CloudNativePG cluster has all its instances ready. Skipped when CloudNativePG is not installed.                                                             |

**Warnings** do not stop the run: workloads with a single replica on the node (they go down during the drain), PodDisruptionBudgets that allow no disruption (the drain waits on them until `common_upgrade_drain_timeout`; Longhorn's instance-manager budgets always show up on a storage node, and what happens to them on a cordon depends on Longhorn's `node-drain-policy` setting), workloads that are already down before the run.

**Dry run.** `--check` upgrades nothing and drains nothing. It refreshes the apt index, then prints for each host the number of packages, whether a reboot is pending and the warnings. It also names the database primaries that would be switched over. A gate that would stop a real run, or a database primary with no ready replica to take over, is reported and the dry run ends non-zero.

**Resume.** A run that fails before its node is back leaves it cordoned and annotated; one that fails waiting for the node's DaemonSet pods leaves it annotated only. Fix the cause and run the same command again: the annotated node is tolerated by the gates and picked up where it stopped. A node cordoned by someone else stops the run, whether it is another node or the one being upgraded; list a node held on purpose in `common_upgrade_ignore_nodes` and the play neither upgrades it nor counts it as unhealthy. A node that is powered off cannot be reached at all: leave it out with `--limit '!<node>'` as well.

Variables go through the playbook arguments, for example:

```sh
ohmlab provision upgrade-os -- --limit worker-1 -e '{"common_upgrade_skip_gates": ["databases"]}'
```

| Variable                              | Default                         | What it bounds                                                                            |
| ------------------------------------- | ------------------------------- | ----------------------------------------------------------------------------------------- |
| `common_upgrade_apt_timeout`          | `3600`                          | Longest an apt run may take (kernel and firmware packages are slow on SD cards and USB).  |
| `common_upgrade_apt_lock_timeout`     | `600`                           | How long to wait for another apt or dpkg process to release its lock.                     |
| `common_upgrade_drain_timeout`        | `900`                           | Longest a drain may take (PodDisruptionBudgets, storage replicas rebuilding).             |
| `common_upgrade_reboot_timeout`       | `900`                           | Longest a host may take to answer over ssh after a reboot.                                |
| `common_upgrade_node_ready_timeout`   | `900`                           | Longest a rebooted node may take to report Ready.                                         |
| `common_upgrade_recovery_timeout`     | `1800`                          | Longest to wait for workloads, volumes and databases before the run stops.                |
| `common_upgrade_poll_delay`           | `15`                            | Pause between two polls of the cluster.                                                   |
| `common_upgrade_replica_wait`         | `3600`                          | Longhorn replica replenishment wait while a node is out, `0` leaves it alone.             |
| `common_upgrade_force_reboot`         | `false`                         | Reboot even when the system does not ask for it.                                          |
| `common_upgrade_drain_force`          | `false`                         | Let the drain delete pods that no controller owns (they are lost for good).               |
| `common_upgrade_ignore_nodes`         | `[]`                            | Nodes the run leaves alone: not upgraded, not counted as unhealthy.                       |
| `common_upgrade_skip_gates`           | `[]`                            | Health gates to skip: `nodes`, `quorum`, `upgrade-controller`, `storage`, `databases`.    |
| `common_upgrade_node_name`            | the inventory name              | The node's name in the cluster, when it differs from its inventory name.                  |
| `common_upgrade_annotation`           | `ohmlab.fr/os-upgrade-cordon`   | The node annotation that marks a node this play cordoned.                                 |

### Debian major version upgrade

Upgrade all hosts in-place from one Debian release to the next (e.g. bookworm → trixie). K3s nodes are automatically **drained** before the upgrade and **uncordoned** after reboot. Hosts are processed one at a time (`serial: 1`).

1. Set the target release in `inventory/group_vars/all.yml` (or pass it as extra var):

```yaml
common_dist_upgrade_target_release: trixie
```

2. Run the dist-upgrade:

```sh
./run.sh -p ./ansible/install.yml -t dist-upgrade
```

> **Notes**:
>
> *Hosts already running the target release are automatically skipped.*
>
> *Ensure `kubectl` is configured locally — the drain/uncordon commands run from your workstation.*
>
> *After a major upgrade, re-run the full infra playbook to reconcile Docker repos and other codename-dependent configuration: `./run.sh -p ./ansible/install.yml -u`*

### Ansible collection updates

Update pinned Ansible Galaxy collections to the latest compatible version before running a playbook:

```sh
./run.sh -p ./ansible/install.yml -u
```

Collection version ranges are pinned in [ansible/collections/requirements.yml](../ansible/collections/requirements.yml). Bump the major range when upgrading to a new major release.

### Ansible vault

Edit encrypted secrets:

```sh
cd ansible && ansible-vault edit inventory/group_vars/vault.yml
```

### Docker image updates (gateway)

Image versions for gateway services (HAProxy, PiHole, WireGuard) are managed in `inventory/group_vars/gateway.yml`. Update the `version` field and re-run the gateway playbook:

```sh
./run.sh -p ./ansible/install.yml -t gateway
```

### K3s version updates

The K3s version is pinned in two places that Renovate bumps together in one PR:

- `system-upgrade.k3s.version` in [argo-cd/instances/\<instance\>/values/core/system-upgrade.yaml](../argo-cd/instances/_example/values/core/system-upgrade.yaml): the version the running cluster is upgraded to. The [system-upgrade-controller](https://github.com/rancher/system-upgrade-controller) applies it in-cluster, control-plane nodes one at a time then the agents, inside the maintenance window set in [argo-cd/apps/system-upgrade/values.yaml](../argo-cd/apps/system-upgrade/values.yaml) (every night, 02:00–06:00 Europe/Paris).
- `k3sVersion` in `inventory/group_vars/k3s.yml` (plus the example inventory and the role default): the version ansible installs on new or re-provisioned nodes.

Merging the PR is the upgrade: it starts in the next window, or right away if merged during one. Follow it with `kubectl -n system-upgrade get plans,jobs` and `kubectl get nodes`.

Kubernetes does not support skipping a minor version, so Renovate opens one PR per minor, and minor bumps wait for approval on the dependency dashboard (patch bumps open on their own, after a week of soak). Before approving a minor:

1. Check that every chart deployed on the cluster supports the new Kubernetes minor.
2. In the same PR, bump by hand `KUBECTL_VERSION` in `cli/Dockerfile` and `controller.job.kubectlImage` in `argo-cd/apps/system-upgrade/values.yaml` to that minor (Renovate only moves their patch version).

### Kubernetes application updates

Application chart versions are managed via GitOps — update the Helm chart version in the relevant `argo-cd/apps/<app>/Chart.yaml` and push. ArgoCD auto-syncs the change.

One app has an order of its own: `argocd-agent`, on [remote clusters](09-topologies/50-remote-clusters.md), must run the exact version of the hub's principal, and moves [before the hub](09-topologies/50-remote-clusters.md#changing-the-agents-version).

### Releases

Three parts are released from this repository, each with its own version, release PR, changelog, git tag and GitHub release:

| Part | Published as | Git tag | Changelog |
|---|---|---|---|
| `ohmlab` CLI (`cli/`) | binaries on the GitHub release, image `ghcr.io/this-is-tobi/ohmlab/cli:X.Y.Z` | `vX.Y.Z` | `cli/CHANGELOG.md` |
| bootstrap chart (`charts/ohmlab`) | `oci://ghcr.io/this-is-tobi/charts/ohmlab`, version `X.Y.Z` | `chart-vX.Y.Z` | `charts/ohmlab/CHANGELOG.md` |
| catalog (`argo-cd/apps`) | `oci://ghcr.io/this-is-tobi/ohmlab/catalog:X.Y.Z` | `catalog-vX.Y.Z` | `argo-cd/apps/CHANGELOG.md` |

release-please opens one release PR per part from the conventional commits under its directory (Renovate's dependency bumps there are `fix(deps)`, `feat(deps)` for a major); merging it publishes that part only, signed and with a build provenance, and the chart and the catalog are then checked the way an adopter would use them (anonymous pull of the published digest, signature, provenance, render with the example instance: `scripts/ci/verify-chart.sh`, `scripts/ci/verify-catalog.sh`). The CLI release stays marked "Latest". The chart README is generated by helm-docs from `charts/ohmlab/README.md.gotmpl` (`helm-docs --chart-search-root charts/ohmlab`); CI fails when it is stale.

## Architecture

### Two ArgoCD instances

The cluster runs **two** ArgoCD instances with very different roles:

| Instance     | Namespace       | Purpose                                                                                                                               |
| ------------ | --------------- | ------------------------------------------------------------------------------------------------------------------------------------- |
| **core**     | `argocd-system` | The engine. Runs the `manager` ApplicationSet that drives every other app. Not user-facing.                                           |
| **personal** | `argo-cd`       | A user-facing sandbox at `gitops.<domain>`. Driven by core, but has no `manager` itself — used through the UI for ad-hoc deployments. |

Both instances are deployed from the same chart at [argo-cd/apps/argo-cd/](../argo-cd/apps/argo-cd/), differentiated by their per-instance values files.

### App-of-apps flow

```mermaid
flowchart TB
    subgraph cli["Operator (CLI)"]
        runsh["./run.sh -b mylab"]
    end

    subgraph bootstrap["Helm release: ohmlab (argocd-system)"]
        coreArgo["core ArgoCD"]
        projC["AppProject: admin-core"]
        projT["AppProject: admin-tenant"]
        rootAS["AppSet: manager (root)"]
    end

    subgraph generated["Per-instance generated"]
        instApp["Application: instance-mylab"]
        coreAS["AppSet: core-mylab"]
        tenantAS["AppSet: tenant-mylab"]
    end

    subgraph apps["Leaf Applications"]
        selfApp["ohmlab (self)"]
        coreApps["longhorn, cert-manager,<br/>vault-operator, keycloak,<br/>prometheus-stack, ..."]
        tenantApps["argo-cd (personal),<br/>gitea, mattermost,<br/>rustfs, teleport, ..."]
    end

    subgraph git["Git repository"]
        instYaml["argo-cd/instances/<br/>mylab/instance.yaml"]
        coreJson["argo-cd/instances/<br/>mylab/core.yaml"]
        tenantJson["argo-cd/instances/<br/>mylab/tenant.yaml"]
        appCharts["argo-cd/apps/&lt;app&gt;/"]
        coreVals["argo-cd/instances/<br/>mylab/values/core/"]
        tenantVals["argo-cd/instances/<br/>mylab/values/tenant/"]
    end

    runsh -->|helm install| bootstrap
    rootAS -->|discovers| git
    rootAS -->|renders| instApp
    instApp -->|emits| coreAS
    instApp -->|emits| tenantAS
    coreAS -->|reads| coreJson
    tenantAS -->|reads| tenantJson
    coreAS -->|generates| selfApp
    coreAS -->|generates| coreApps
    tenantAS -->|generates| tenantApps
    selfApp -.->|adopts release| bootstrap
    coreApps -->|chart from| appCharts
    coreApps -->|values from| coreVals
    tenantApps -->|chart from| appCharts
    tenantApps -->|values from| tenantVals
```

Adding a new instance is purely declarative — just create a folder under [argo-cd/instances/](../argo-cd/instances/) (with `instance.yaml` + `core.yaml` + `tenant.yaml`) and a matching `argo-cd/instances/<name>/values/{core,tenant}/` tree. The root manager picks it up on its next reconciliation:

1. Create `argo-cd/instances/<name>/instance.yaml` (cluster destination, repos, project bindings).
2. Create `argo-cd/instances/<name>/core.yaml` and/or `argo-cd/instances/<name>/tenant.yaml`.
3. Create `argo-cd/instances/<name>/values/core/` and/or `argo-cd/instances/<name>/values/tenant/` with at least a `ohmlab.yaml` (under `core/`) for the self-managed bootstrap App when shipping core on that cluster.
4. Bootstrap the **first** instance with `./run.sh -b <name>` against its target cluster; subsequent instances are then picked up automatically by the existing root manager.

### Topologies

The instances of one repository can share one cluster or spread over many: one instance with both tiers, a platform team's management cluster with its environments, or a provider's with a cluster per customer. [Topologies](09-topologies/README.md) describes each case and the mechanisms they combine: a remote Vault, remote clusters and clusters shared between instances.

### Tier-flexible apps

A few apps (cert-manager, keycloak, prometheus-stack, ...) fit either tier: [`_example`](../argo-cd/instances/_example) lists them in both, and an instance enables each in exactly one. [Where an app runs](09-topologies/README.md#where-an-app-runs) says where to enable which.

### Splitting infra and values across two repositories

Per-instance values live alongside the rest of the instance metadata (`argo-cd/instances/<inst>/values/{core,tenant}/<app>.yaml`). For most setups keeping everything in a single repo is the simplest option.

On a remote cluster with an agent, the cluster itself reads this repository, and its admins can: [a provider gives each customer one](09-topologies/30-service-provider.md#a-repository-per-customer).

If you need to keep the chart catalog public while keeping per-instance values (which often contain hostnames, secrets references, OIDC client IDs, etc.) in a private repository, the `instance-manager` chart supports it natively:

```yaml
# argo-cd/instances/<inst>/instance.yaml
repoURL: https://github.com/this-is-tobi/ohmlab.git # public: charts + this file
valuesRepoURL: https://github.com/<you>/mylab-private.git # private: values tree only
targetRevision: main
```

When `valuesRepoURL` is set, the child AppSets attach **two** git sources to every generated `Application`:

- `repoURL` (the chart source) — used to fetch `argo-cd/apps/<app>/`.
- `valuesRepoURL` (the `$values` ref) — used to fetch `argo-cd/instances/<inst>/values/<tier>/<app>.yaml`.

In the values repository, mirror the path layout exactly:

```
mylab-private/                                # your private repo root
└─ argo-cd/
   └─ instances/
      └─ <inst>/
         └─ values/
            ├─ core/<app>.yaml
            └─ tenant/<app>.yaml
```

Per-app overrides also exist if a single app needs a different layout — `valuesPath` overrides the whole path, useful for charts that ship in their own repository entirely.

### Keeping the instance in a repository of its own

The product (the charts and the `instance-manager` chart) and an instance (its `instance.yaml`, `core.yaml`, `tenant.yaml` and values) can live in two repositories, and the product can come from git or from the published OCI catalog. The root manager reads the instances from one repository and its chart from the other:

```yaml
# argo-cd/instances/<inst>/values/core/ohmlab.yaml (the bootstrap chart)
rootManager:
  repoURL:
    sources: https://github.com/this-is-tobi/ohmlab.git # the instance-manager chart: a git URL, or oci://<registry>/<path>/catalog
    values: https://github.com/<you>/<instance-repo>.git  # where argo-cd/instances/* lives
  sourcesRevision: ""  # revision of `sources` alone: a git revision, or the exact version of an oci:// bundle
  targetRevision: main # revision of the values repository
```

The instance then takes its tier files and values from its own repository and its charts from a catalog:

```yaml
# argo-cd/instances/<inst>/instance.yaml
repoURL: https://github.com/<you>/<instance-repo>.git # this file, core.yaml, tenant.yaml and the values
catalogs:
  product:
    repoURL: https://github.com/this-is-tobi/ohmlab.git # or oci://<registry>/<path>/catalog
    version: main                                        # a git revision, or the exact bundle version
defaultCatalog: product
```

- With an `oci://` source, `rootManager.repoURL.values` and an exact `rootManager.sourcesRevision` are required: a bundle cannot be listed for instances, and an unset version would follow the newest one. The render fails without them.
- When `projects.<scope>.sourceRepos` is empty, an AppProject allows the `sources` and `values` repositories plus `projects.<scope>.extraSourceRepos` (a registry catalog, another bundle). A bundle is listed with its `oci://` scheme, a registry path without one. An explicit list is kept as written.
- Bootstrap from a checkout of the product, pointing at the instance folders: `./run.sh -b <inst> -i ../<instance-repo>/argo-cd/instances`.
- A private instance repository needs its password on the cluster before the bootstrap, as Vault comes later. Give a token that can only read it:

  ```bash
  read -rs TOKEN && export TOKEN   # paste it: it stays out of the shell's history
  kubectl create namespace argocd-system
  jq -n '{apiVersion: "v1", kind: "Secret",
      metadata: {name: "repo-instances", namespace: "argocd-system", labels: {"argocd.argoproj.io/secret-type": "repository"}},
      stringData: {type: "git", url: "https://github.com/<you>/<instance-repo>.git", username: "argocd", password: $ENV.TOKEN}}' \
    | kubectl create -f -
  ```

- The Ansible inventory can move with the instance. Point `ANSIBLE_INVENTORY` at a directory laid out like `ansible/inventory-example`: `ANSIBLE_INVENTORY=../<instance-repo>/ansible/inventory ./run.sh -p ./ansible/install.yml`. The files the roles generate (`.k3sToken`, `.k3sCaData`, `.pihole_password`, `.wireguard_password`, and `.pi_password` from `scripts/setup-pi.sh`) are written next to that inventory, so the instance repository has to ignore them. Set `ANSIBLE_VAULT_PASSWORD_FILE` when the vault password is not `ansible/.vault_password`, and give `k3sCniChartValues` an absolute path, such as `"{{ inventory_dir }}/../../argo-cd/instances/<inst>/values/core/cilium.yaml"`.
- An instance repository runs the product's checks on its pull requests by calling `.github/workflows/validate-instance.yml` of the product, with `ref` (the product revision it consumes), `product-repository` and `instances-path`. The checks are that every top-level values key reaches a chart (Helm drops one that names no dependency and is read by no template, without a word), Vault access, the VaultSeed objects and that they seed every key an app reads, VSO isolation, that each Application's project allows its destination and its sources, that the root manager can read its chart, that a remote cluster with an agent has both of its ends, a render of every app the instance enables with its values (`scripts/ci/render-instance.sh`), and that instances sharing a cluster do not collide. With `k3s-vars-path` (the inventory's `group_vars/k3s.yml`, for instances that share one cluster) it also checks that CoreDNS has one owner: the chart's `coredns.enabled` and `k3sBundledCoreDns` agree. The product can call the same workflow on an instance repository (`instance-repository`, `instance-ref`) to check its own changes against that instance before they merge. With `base-ref` (a pull request's base), it renders the instance from both revisions and fails when the change would delete or rename an object on that instance's cluster; objects whose content changes are listed in the job summary, which is where a renamed Vault mount or Keycloak realm shows.

### Sync waves

Apps are reconciled in `syncWave` order. The waves of the example instance, from [`_example/core.yaml`](../argo-cd/instances/_example/core.yaml) and [`_example/tenant.yaml`](../argo-cd/instances/_example/tenant.yaml):

| Wave  | Tier   | Apps                                                                                                                                                                                                                                       |
| ----- | ------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| -10   | core   | `ohmlab` (self)                                                                                                                                                                                                                            |
| 0     | core   | `longhorn`                                                                                                                                                                                                                                 |
| 5     | core   | `cilium`                                                                                                                                                                                                                                   |
| 10    | core   | `cert-manager`, `vault-operator`                                                                                                                                                                                                           |
| 11    | core   | `argocd-agent` (a remote cluster only), `ohmlab-controller`, `traefik`                                                                                                                                                                     |
| 12    | core   | `apisix`                                                                                                                                                                                                                                   |
| 13    | core   | `trust-manager`                                                                                                                                                                                                                            |
| 15    | core   | `kyverno`                                                                                                                                                                                                                                  |
| 20    | core   | `cloudnative-pg`, `sops`, `vault`                                                                                                                                                                                                          |
| 30    | core   | `keycloak`                                                                                                                                                                                                                                 |
| 40    | core   | `teleport`                                                                                                                                                                                                                                 |
| 50    | core   | `falco`, `prometheus-stack`, `trivy-operator`                                                                                                                                                                                              |
| 60    | core   | `crowdsec`, `k3s`, `system-upgrade`                                                                                                                                                                                                        |
| 80–98 | tenant | the [tier-flexible apps](#tier-flexible-apps), when an instance enables them in this tier (`longhorn` 80, `cilium` 82, `apisix` and `cert-manager` 85, `vault` 90, `keycloak` 95, `teleport` 96, `prometheus-stack` 97, `crowdsec` 98) |
| 100   | tenant | `argo-cd` (personal)                                                                                                                                                                                                                       |
| 110   | tenant | `actions-runner-controller`, `argo-workflows`, `coder`, `gitea`, `harbor`, `mattermost`, `mlflow`, `outline`, `rustfs`, `sonarqube`, `vaultwarden`                                                                                         |
| 200   | tenant | `homepage`                                                                                                                                                                                                                                 |

### Core Services

Core services provide the foundation for the platform:
- **Longhorn** *- storage management in the cluster.*
- **Traefik** *- ingress controller & Gateway API implementation to expose services.*
- **Cert-Manager** *- certificate management for TLS.*
- **Vault Operator** *- secret management for services deployments.*
- **Trust-Manager** *- publishes Vault's CA as a ConfigMap for Traefik's backend TLS validation.*
- **Kyverno** *- admission policy enforcement.*
- **ArgoCD** *- deployment management following GitOps.*
- **CloudNative-PG** *- PostgreSQL operator for databases.*

### Platform Services

Platform services are deployed on top of core services:
- **Keycloak** *- identity and access management (SSO).*
- **Gitea** *- self-hosted Git service.*
- **Mattermost** *- team communication.*
- **And more...*

## Known issues

At the moment, `mattermost` and `outline` images are not `arm64` compatible so their deployment are using custom mirror image with compatibility (see. [this repo](https://github.com/this-is-tobi/multiarch-mirror) and associated ArgoCD applications).

The [official Harbor helm chart](https://artifacthub.io/packages/helm/harbor/harbor) cannot be used due to arm64 incompatibility, the [Bitnami distribution](https://artifacthub.io/packages/helm/bitnami/harbor) is used instead.
