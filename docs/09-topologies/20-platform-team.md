# Platform team

A company's platform team runs a management cluster and its environments on managed clusters: development and pre-production share one, production has its own. The example is [`examples/platform-team`](../../examples/platform-team), whose README lists the placeholders to replace.

```mermaid
flowchart LR
    subgraph core[core cluster]
        argo[core Argo CD]
        vault[(Vault, the hub)]
    end
    subgraph np[nonprod cluster]
        layer1[nonprod: cluster layer]
        dev[dev: dev-*]
        preprod[preprod: preprod-*]
    end
    subgraph pc[prod cluster]
        prod[prod: layer + apps]
    end
    np -->|its agent fetches what to deploy| argo
    pc -->|its agent fetches what to deploy| argo
    np -->|jwt-dev, jwt-preprod, jwt-nonprod| vault
    pc -->|jwt-prod| vault
```

| Instance | Cluster | Tiers | Runs |
| --- | --- | --- | --- |
| `platform` | core (in-cluster) | core | the core Argo CD (ohmlab chart, root manager), Vault as the hub, the controller, Keycloak for the admins, cert-manager, trust-manager, Traefik, CloudNativePG, Kyverno, prometheus-stack |
| `nonprod` | nonprod | core | the cluster layer: the hub's agent, cert-manager, Traefik (one Gateway for both environments), the Vault Secrets Operator alone, CloudNativePG, Kyverno, Prometheus and Alertmanager |
| `dev` | nonprod | tenant | Keycloak (realm `dev`) and the apps, prefix `dev-` |
| `preprod` | nonprod | tenant | the same, prefix `preprod-` |
| `prod` | prod | core and tenant | the cluster layer, Keycloak (realm `prod`) and the apps |

## What each instance sets

- **`platform`**, the hub: `vault-operator` lists the remote clusters and their instances under `spokeClusters`, and seeds every remote app's secrets on that instance's own mount ([a remote Vault](40-remote-vault.md)). Its `ohmlab` values declare the two clusters, run the principal their agents call, and give each remote instance and tier a project that allows its cluster and namespaces only, with the password of the instances repository for that cluster ([remote clusters](50-remote-clusters.md)).
- **`nonprod`** owns what the two environments share on their cluster ([shared clusters](60-shared-clusters.md)): the agent that lets the hub deploy there (`argocd-agent`), one Traefik whose Gateway has a listener per environment's wildcard, and one Kyverno whose built-in exceptions also cover the prefixed namespaces of the tenants' apps.
- **`dev` and `preprod`** each set `vault.hub: platform`, a `namespacePrefix`, and `names.gateway: nonprod-gateway`, the layer's Gateway. Each route names its environment's listener (`listener: https-dev`): a listener serves only the hosts under its own wildcard. Each runs its own Keycloak, whose realm is the instance's: a remote Keycloak imports its own realm alone, without the system realm and its clients.
- **`prod`** holds both tiers, and the agent, as it is alone on its cluster.

A remote cluster's layer runs the Vault Secrets Operator alone, pointed at the hub's route: three switches in `vault-operator` (`vault-operator.enabled`, `vault.enabled` and `vaultOidcCredentials.enabled`, all false) and `vso.defaultVaultConnection.address`.

## Bootstrap order

1. In the values of every cluster's cert-manager, a DNS-01 issuer for the Gateways' wildcard certificates, and on the core cluster for Argo CD's own. On each managed cluster, the Gateway API CRDs ([both](50-remote-clusters.md#managed-clusters)).
2. On the core cluster, the password of the instances repository if it is private ([how](../03-installation.md#keeping-the-instance-in-a-repository-of-its-own)), then `./run.sh -b platform -i <instance repository>/argo-cd/instances`. The root manager deploys `platform`, whose Vault and controller create every instance's mounts, roles and seeds.
3. Once the hub's Vault and its `ohmlab` Application are in sync: the DNS names of the hub's Gateway, Vault's among them, and of the principal, and the password of the instances repository in Vault ([giving the clusters the values repository](50-remote-clusters.md#giving-the-clusters-the-values-repository)).
4. `ohmlab cluster add nonprod --cluster-context <context>`, then the same for `prod` ([adding a cluster](50-remote-clusters.md#adding-a-cluster)). Each cluster's agent then receives its instances, `dev` and `preprod` with `nonprod`. Their apps all sync at once, as sync waves alone order nothing ([installation](../03-installation.md)): an app that syncs before its cluster's layer is up fails, retries ten times over about half an hour, then waits for the next commit or a sync by hand.
5. The other values seeded empty, by hand: each cluster's Alertmanager webhook.

## Promotion by catalog version

Each instance pins the catalog it takes its charts from (`catalogs.release.version` in `instance.yaml`). A release reaches `dev` first; `preprod` follows once `dev` runs it cleanly, then `prod`. The layers move with their clusters' environments: `nonprod` with `preprod` at the latest, as both environments run on it. CI renders every instance from the change under test, whatever it pins, so a pin moves nothing on its own.

A release that brings another version of argocd-agent needs one step before: [pin the agents' version](50-remote-clusters.md#changing-the-agents-version), or `nonprod` is cut off from the hub until `platform` has the release too.

## Adding an environment

To add `qa` on the nonprod cluster:

1. Copy `dev` as `qa`, with the prefix `qa-`, the realm and domains of `qa`, and `listener: https-qa` on its apps' routes.
2. On `platform`: a `qa` entry under the `nonprod` cluster's `spokeClusters` instances, the seeds of its apps on the mount `qa`, and a project `qa-tenant` for the cluster `nonprod` and `qa-*`, with its repository Secret (`vso.vaultStaticSecrets`).
3. On `nonprod`: a listener for `*.qa.example.com` (`gateway.extraWildcardListeners` in Traefik's values) and its name on the certificate (`gateway.extraDnsNames`), and `qa-rustfs` in Kyverno's `exceptionNamespaces`.

`check-vault-seeds.sh` names any key the new instance's apps read that the hub does not seed, and `check-shared-clusters.sh` any namespace or object it shares with another instance of the cluster.

## What the shared cluster does not isolate

`dev` and `preprod` are kept apart by their KV mounts, jwt mounts, roles bound to their own namespaces and projects, not by their cluster: they share one trust domain, and an admin of the nonprod cluster can read both. Give an environment its own cluster when that matters.
