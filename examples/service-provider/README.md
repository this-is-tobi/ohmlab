# A service provider's instances

An instance repository for a provider that runs the platform for its customers, each on a cluster of its own:

| Instance | Cluster | Tiers | Runs |
| --- | --- | --- | --- |
| `provider` | core (in-cluster) | core | the core Argo CD with the root manager, Vault as the hub, the ohmlab controller, Keycloak for the provider's admins, cert-manager, trust-manager, Traefik, CloudNativePG, Kyverno, prometheus-stack |
| `customer-a` | customer-a | core and tenant | the cluster layer (the hub's agent, cert-manager, Traefik, the Vault Secrets Operator alone, CloudNativePG, Kyverno, Prometheus and Alertmanager), its own Keycloak (realm `customer-a`), Gitea, Mattermost, RustFS, Vaultwarden |
| `customer-b` | customer-b | core and tenant | the same, realm `customer-b` |

The core Argo CD deploys every instance, to the customers' clusters through an agent there (`argocd-agent`), so it holds no credential of theirs. Each customer reads its own KV mount on the provider's Vault, through a jwt mount that validates its cluster's tokens alone: a customer's cluster, keys, mounts, policies, Argo CD projects and values repository are its own. `customer-a` runs on a managed cluster whose issuer publishes its keys, which Vault fetches; `customer-b` runs on a cluster without a public issuer, whose keys are pinned. The product's CI checks this folder against its own charts whenever they change.

## Use it

1. Copy this folder into a repository of your own, and set its URL in every `instance.yaml` (`repoURL`) and in `provider/values/core/ohmlab.yaml` (`rootManager.repoURL.values`). The root manager finds the instances there, and takes its own chart from the catalog bundle (`rootManager.repoURL.sources`), as the instances do.
2. Replace the placeholders:
   - the domains (`provider.example.com`, `agents.provider.example.com` included, which the customers' clusters call, `customer-a.example.net`, `customer-b.example.net`) and the git server (`git.example.org`);
   - in `provider/values/core/vault-operator.yaml`: `customer-a`'s OIDC issuer, at its provider (`oidcDiscoveryUrl`, `oidc.example.org` here), which the provider's Vault must reach over HTTPS, and `customer-b`'s public keys (`publicKeys`, from `kubectl get --raw /openid/v1/jwks` on that cluster, each key as PEM), to pin again when the cluster rotates them;
   - the customers' outbound addresses and the admins' network (`gateway.sourceRange` there, documentation ranges here), the only sources the Vault route admits;
   - the catalog version each instance pins (`catalogs.release.version`), and the root manager's (`rootManager.sourcesRevision`).

   Set the kubeconfig context of your core cluster (`contextName`) and the path of the product's checkout (`product`) in [`ohmlab.yaml`](ohmlab.yaml), which the `ohmlab` commands below read.
3. Create an empty repository per customer (`valuesRepoURL` in its `instance.yaml`), and have the CI of this one run [`push-values.sh`](push-values.sh) on every push to the main branch, with credentials that can write there. It copies each customer's `values/`, which the customer's cluster reads and its admins can too: this repository, with all the customers, stays the provider's.
4. Add a DNS-01 issuer of the provider's or the customer's DNS provider, named `letsencrypt-dns-prod`, to `clusterIssuers` in the `cert-manager` values of every cluster's layer: the Gateways' wildcard certificates need it, and on the core cluster Argo CD's own. On each customer's cluster, install the Gateway API CRDs: the bootstrap installs them on the core cluster only. [Managed clusters](../../docs/09-topologies/50-remote-clusters.md#managed-clusters) shows how, for both.
5. Bootstrap the core cluster from a checkout of the product at that version (tag `catalog-v<version>`): `./run.sh -b provider -i <this repository>/argo-cd/instances`, after [giving the core cluster this repository's password](../../docs/03-installation.md#keeping-the-instance-in-a-repository-of-its-own). The root manager then picks up the customers' instances, which wait for their clusters.
6. Once the `ohmlab` Application of `provider` is in sync:
   - point the names of the Gateway, `*.provider.example.com`, to the address of the Service `traefik` (`kubectl -n traefik get service traefik`), and `agents.provider.example.com` to that of the principal (`kubectl -n argocd-system get service argocd-agent-principal`): the other clusters call `vault.provider.example.com` and `agents.provider.example.com`;
   - set in Vault, at `ohmlab/platforms/production/core/argo-cd`, a token per customer that can only read its values repository, keys `repositories.<customer>.username` and `repositories.<customer>.password`, seeded empty ([how](../../docs/09-topologies/50-remote-clusters.md#giving-the-clusters-the-values-repository)).
7. Connect each customer's cluster, from this repository:

   ```bash
   ohmlab cluster add customer-a --cluster-context <customer-a's kubeconfig context>
   ohmlab cluster add customer-b --cluster-context <customer-b's kubeconfig context>
   ```

   It says what is missing, if anything is, and ends once the cluster receives its instance.
8. Set the other values seeded empty by hand: each cluster's Alertmanager webhook (`<customer>/platforms/production/core/prometheus-stack`, and the provider's own on `ohmlab`).

To add a customer, or let one go, follow [the topology's steps](../../docs/09-topologies/30-service-provider.md#onboarding-a-customer).

## Read more

- [The service provider topology](../../docs/09-topologies/30-service-provider.md), which walks through this folder.
- [Remote clusters](../../docs/09-topologies/50-remote-clusters.md): how the agents work, and what to do when a side is away.
- [The example instance](../../argo-cd/instances/_example), which documents every field these files set.
