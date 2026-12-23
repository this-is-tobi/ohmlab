# Service provider

A provider runs the platform for its customers, each on a cluster of its own, from one management cluster. The example is [`examples/service-provider`](../../examples/service-provider), whose README lists the placeholders to replace.

```mermaid
flowchart LR
    subgraph core[provider's cluster]
        argo[core Argo CD]
        vault[(Vault, the hub)]
    end
    subgraph a[customer-a's cluster]
        ia[customer-a: layer + apps]
    end
    subgraph b[customer-b's cluster]
        ib[customer-b: layer + apps]
    end
    a -->|its agent fetches what to deploy| argo
    b -->|its agent fetches what to deploy| argo
    a -->|jwt-customer-a, keys from its issuer| vault
    b -->|jwt-customer-b, keys pinned| vault
```

| Instance | Cluster | Tiers | Runs |
| --- | --- | --- | --- |
| `provider` | core (in-cluster) | core | as `platform` in [the platform team's case](20-platform-team.md): the core Argo CD, Vault as the hub, the controller, Keycloak for the provider's admins, the core's own layer |
| `customer-a` | customer-a | core and tenant | the cluster layer, its own Keycloak and the apps; Vault reads the cluster's keys from its issuer |
| `customer-b` | customer-b | core and tenant | the same, with the cluster's keys pinned: a cluster without a public issuer |

Each customer is one instance with both tiers, alone on its cluster, so no layer is shared and no namespace needs a prefix. Each customer's Keycloak serves its own users alone: a remote Keycloak imports its own realm, without the provider's system realm.

## What keeps customers apart

| Between | Kept apart by |
| --- | --- |
| Two customers | their clusters, their clusters' keys, their agents' certificates, their jwt mounts, their KV mounts, their policies, their Argo CD projects and their values repositories |
| A customer and the provider's own secrets | the system mount `ohmlab` and the provider's own mount appear in no customer's policy |
| A customer and every write | read-only policies: only the controller, on the provider's cluster, writes |

A customer's cluster can present only tokens signed by its own keys, which only its own jwt mount accepts, for roles bound to its own namespaces and policies on its own mount. Its project lets the core Argo CD deploy its Applications to its cluster alone, and its agent only gets those. The provider holds no credential of a customer's cluster, but decides what runs there. [A remote Vault](40-remote-vault.md) explains what the hub creates per instance.

## A repository per customer

A customer's cluster reads the values of its apps itself, so its admins can read that repository: it must hold no other customer's. The provider still works in one repository, where the checks see every instance, and each customer's `values/` folder is copied to a repository of the customer's own, which its `instance.yaml` names in `valuesRepoURL`:

```mermaid
flowchart LR
    repo[(provider's repository<br/>every instance)] -->|CI: push-values.sh| va[(customer-a<br/>its values)]
    repo -->|CI: push-values.sh| vb[(customer-b<br/>its values)]
    repo --> hub[core Argo CD]
    va --> a[customer-a's cluster]
    vb --> b[customer-b's cluster]
```

[`push-values.sh`](../../examples/service-provider/push-values.sh) makes the copies. Run it from the CI on every push to the main branch, with credentials that can write to the customers' repositories. A change made in a copy is lost at the next run. The apps and their versions (`core.yaml`, `tenant.yaml`, `instance.yaml`) stay in the provider's repository, which the hub alone reads: a new app can reach a cluster a moment before its values, and syncs once they are there.

On the hub, each customer has its own password under `repositories` in Vault, and the base projects list its repository in `extraSourceRepos`. The customers' projects all inherit that list, so it does not keep them apart: each cluster having the password of its own repository alone does.

## Onboarding a customer

1. Create the customer's values repository, empty, with a token that can only read it for its cluster. Copy a customer folder under the customer's name, with its domains, its cluster's name, its `valuesRepoURL` and its own Keycloak realm.
2. On `provider`:
   - in `vault-operator`, a `spokeClusters` entry for the customer's cluster, with `agent: true`, its issuer (`oidcDiscoveryUrl`) or its public keys (`publicKeys`), and the customer's instance with its apps;
   - the seeds of the customer's apps, on the mount named after it (`check-vault-seeds.sh` names every key missing), and its entry under `repositories` in the hub's own `argo-cd` seed;
   - the cluster's outbound addresses in `gateway.sourceRange`, which the hub's route to Vault admits;
   - in `ohmlab`, a `clusters` entry with `agent: true`, the customer's repository in `extraSourceRepos`, and per tier a project for the customer's cluster and its repository Secret.
3. Commit, and set the password of the customer's repository in Vault, under `repositories.<customer>` ([how](50-remote-clusters.md#giving-the-clusters-the-values-repository)).
4. The Gateway API CRDs on the customer's cluster, and a DNS-01 issuer in its `cert-manager` values ([both](50-remote-clusters.md#managed-clusters)), then `ohmlab cluster add <customer> --cluster-context <context>` ([adding a cluster](50-remote-clusters.md#adding-a-cluster)).

## Offboarding a customer

If you no longer trust the customer's cluster, start with `ohmlab cluster remove <customer>`: while Git still tells which instances are its own, it ends its agent's login and theirs at once. It exits non-zero, as the hub still declares the cluster. Then, in every case:

1. Remove the customer's folder. The root manager drops its instance but leaves its two ApplicationSets, so that a folder lost by mistake takes nothing down. Delete them, and their Applications go too: `kubectl -n argocd-system delete applicationset core-<customer> tenant-<customer>`. What they deployed stays, as no Application carries the resources finalizer: retire the customer's cluster, or clean it by hand.
2. On `provider`, remove the customer's `clusters` entry, projects, repository and repository Secrets in `ohmlab`, its seeds and its `spokeClusters` entry in `vault-operator`, and its outbound addresses from `gateway.sourceRange`.
3. `ohmlab cluster remove <customer>`: Vault's configuration only adds, so until then the cluster's agent still logs in and renews its certificate. Revoke the token of the customer's repository at the git server.
4. Then in Vault, by hand: the login of the customer's instance (`jwt-<customer>`, which the command names), its KV mount and its policies stay, and the instance goes on reading its secrets, until they are removed ([offboarding](40-remote-vault.md#offboarding-an-instance)), and its seeded data stays with them, as a seed retains its path by default.
