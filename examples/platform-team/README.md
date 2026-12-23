# A platform team's instances

An instance repository for a company's platform team, which runs one management cluster and two managed clusters (CNI and storage come with them):

| Instance | Cluster | Tiers | Runs |
| --- | --- | --- | --- |
| `platform` | core (in-cluster) | core | the core Argo CD with the root manager, Vault as the hub, the ohmlab controller, Keycloak for the admins, cert-manager, trust-manager, Traefik, CloudNativePG, Kyverno, prometheus-stack |
| `nonprod` | nonprod | core | the cluster layer: the hub's agent, cert-manager, Traefik (one Gateway for both environments), the Vault Secrets Operator alone, CloudNativePG, Kyverno, Prometheus and Alertmanager |
| `dev` | nonprod | tenant | Keycloak (realm `dev`), Gitea, Mattermost, RustFS, Vaultwarden, in namespaces prefixed `dev-` |
| `preprod` | nonprod | tenant | the same, prefixed `preprod-` |
| `prod` | prod | core and tenant | the cluster layer, Keycloak (realm `prod`) and the same apps |

The core Argo CD deploys every instance, to the remote clusters through an agent there (`argocd-agent`, in `nonprod` and `prod`), so it holds no credential of theirs. Each remote instance reads its own KV mount on the platform's Vault, through a jwt mount that validates its cluster's tokens. The product's CI checks this folder against its own charts whenever they change.

## Use it

1. Copy this folder into a repository of your own, and set its URL in every `instance.yaml` (`repoURL`) and in `platform/values/core/ohmlab.yaml` (`rootManager.repoURL.values`). The root manager finds the instances there, and takes its own chart from the catalog bundle (`rootManager.repoURL.sources`), as the instances do.
2. Replace the placeholders:
   - the domains (`example.com` and its subdomains, `agents.platform.example.com` included, which the remote clusters call) and the git server (`git.example.org`);
   - each managed cluster's OIDC issuer, at its provider (`spokeClusters[].oidcDiscoveryUrl` in `platform/values/core/vault-operator.yaml`, `oidc.example.org` here), which the platform's Vault must reach over HTTPS;
   - the outbound addresses of the remote clusters and the admins' network (`gateway.sourceRange` there, documentation ranges here), the only sources the Vault route admits;
   - the catalog version each instance pins (`catalogs.release.version`), and the root manager's (`rootManager.sourcesRevision`).

   Set the kubeconfig context of your core cluster (`contextName`) and the path of the product's checkout (`product`) in [`ohmlab.yaml`](ohmlab.yaml), which the `ohmlab` commands below read.
3. Add a DNS-01 issuer of your DNS provider, named `letsencrypt-dns-prod`, to `clusterIssuers` in the `cert-manager` values of every cluster's layer: the Gateways' wildcard certificates need it, and on the core cluster Argo CD's own. On each managed cluster, install the Gateway API CRDs: the bootstrap installs them on the core cluster only. [Managed clusters](../../docs/09-topologies/50-remote-clusters.md#managed-clusters) shows how, for both.
4. Bootstrap the core cluster from a checkout of the product at that version (tag `catalog-v<version>`): `./run.sh -b platform -i <this repository>/argo-cd/instances`. The root manager then picks up the other instances, which wait for their clusters. If this repository is private, [give the core cluster its password first](../../docs/03-installation.md#keeping-the-instance-in-a-repository-of-its-own).
5. Once the `ohmlab` Application of `platform` is in sync:
   - point the names of the Gateway, `*.platform.example.com`, to the address of the Service `traefik` (`kubectl -n traefik get service traefik`), and `agents.platform.example.com` to that of the principal (`kubectl -n argocd-system get service argocd-agent-principal`): the other clusters call `vault.platform.example.com` and `agents.platform.example.com`;
   - if this repository is private, set a token that can only read it in Vault, at `ohmlab/platforms/production/core/argo-cd`, keys `repositories.instances.username` and `repositories.instances.password`, seeded empty ([how](../../docs/09-topologies/50-remote-clusters.md#giving-the-clusters-the-values-repository)): the remote clusters read it with that.
6. Connect each remote cluster, from this repository:

   ```bash
   ohmlab cluster add nonprod --cluster-context <nonprod's kubeconfig context>
   ohmlab cluster add prod --cluster-context <prod's kubeconfig context>
   ```

   It says what is missing, if anything is, and ends once the cluster receives its instances.
7. Set the other values seeded empty by hand: each cluster's Alertmanager webhook (`<instance>/platforms/<env>/core/prometheus-stack`, and the platform's own on `ohmlab`).

## Promote a catalog version

Each instance pins its own catalog version, so a new release reaches `dev` first: raise `catalogs.release.version` in `dev/instance.yaml`, then in `preprod`, then in `prod` once the previous one runs it cleanly. When a release brings another version of argocd-agent, [pin the agents' version first](../../docs/09-topologies/50-remote-clusters.md#changing-the-agents-version): the hub refuses any other than its own.

## Read more

- [The platform team topology](../../docs/09-topologies/20-platform-team.md), which walks through this folder.
- [Remote clusters](../../docs/09-topologies/50-remote-clusters.md): how the agents work, and what to do when a side is away.
- [The example instance](../../argo-cd/instances/_example), which documents every field these files set.
