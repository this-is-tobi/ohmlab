# Remote clusters

The core Argo CD, the management instance's, deploys every instance of the repository to its own cluster. There are two ways to a cluster that is not its own:

| | An agent on the cluster | A fixed token on the hub |
| --- | --- | --- |
| Who connects | the cluster calls the hub | the hub calls the cluster's API server |
| What the hub holds | no credential of the cluster | a cluster-admin token that never expires |
| A cluster behind a NAT or with a private API | works | needs a route from the hub |
| While the hub is away | the cluster goes on repairing what runs there | nothing is repaired |
| Cost on the cluster | a second, reduced Argo CD: about 200 MiB of memory at idle, more with many apps | none |

Use the agent, [argocd-agent](https://github.com/argoproj-labs/argocd-agent), as the examples do. [The fixed token](#a-fixed-token-instead) remains for a cluster too small for it. One hub can use both. Either way the hub decides what runs on the cluster: whoever controls the hub controls its remote clusters.

argocd-agent has not reached 1.0. Its version is pinned on both sides, and [the way back](#from-a-token-to-the-agent-and-back) to a token is one change.

## How the agent works

```mermaid
flowchart LR
    subgraph hub[Hub cluster]
        argo[core Argo CD<br/>UI, ApplicationSets]
        principal[principal]
        vault[(Vault<br/>the agents' CA)]
        argo --- principal
    end
    subgraph remote[Remote cluster]
        agent[agent]
        rargo[reduced Argo CD]
        vso[Vault Secrets Operator]
        apps([the instance's apps])
        agent --- rargo
        rargo -->|applies, repairs| apps
        vso -->|the agent's certificate| agent
    end
    git[(values repository<br/>and catalog)]

    agent -->|1: calls, with its certificate| principal
    vso -->|2: renews the certificate| vault
    rargo -->|3: reads charts and values| git
```

- The hub makes the Applications, as for its own cluster, and its **principal** sends each to the cluster it names. The cluster's Argo CD, the `argocd-agent` app, renders and applies them there, and reports back. The hub's UI shows the state, the live objects and the logs.
- The cluster opens no port. It calls the hub's principal and the hub's Vault, and reads the charts and the values itself.
- Each cluster has a certificate of its own, valid for 14 days, which its Vault Secrets Operator renews every week from the hub's Vault. It only opens the name it carries: a cluster cannot get the Applications of another.

A cluster has one name, the same in the four places that know it: `clusters` in the hub's `ohmlab` values, `spokeClusters` in its `vault-operator` values, `destination.name` in the instances, and `agent.cluster` in the cluster's `argocd-agent` values. `check-agent-clusters.sh` compares them.

## Preparing the hub

Once, for all the clusters. In the hub's `vault-operator` values, the CA that signs the agents' certificates:

```yaml
vault:
  externalConfig:
    agentPrincipal:
      host: agents.example.com
```

In its `ohmlab` values, the principal. A hub that already runs takes this second, once Vault has the first: the principal waits for its certificates, and the UI shows no resource tree while it does. A new hub takes both at once.

```yaml
agentPrincipal:
  enabled: true
  host: agents.example.com
  service:
    type: LoadBalancer
vso:
  enabled: true
argo-cd:
  server:
    extraArgs:
    - --redis=argocd-agent-redis-proxy:6379
```

Then point `agents.example.com` to the address of the Service `argocd-agent-principal`:

```bash
kubectl -n argocd-system get service argocd-agent-principal
```

### The way in

The agent's certificate must reach the principal, so nothing in front may end TLS.

**A load balancer of its own**, as above and in the examples, is the simplest where the cluster's provider gives one. Where all load balancers share the nodes' ports, as with k3s's, port 443 is the ingress controller's: set another in `agentPrincipal.service.port`, and in each cluster's `agent.principal.port`.

**The Gateway** takes a passthrough listener on a port of its own: on the port of the HTTPS listeners, the wildcard one would answer instead. In the hub's `traefik` values:

```yaml
traefik:
  ports:
    agents:
      port: 8445
      expose:
        default: true
      exposedPort: 8445
gateway:
  tlsPassthroughListeners:
  - name: agents-passthrough
    hostname: agents.example.com
    port: 8445
```

Behind a front proxy that speaks PROXY protocol, give this port the `proxyProtocol.trustedIPs` of `websecure` too. In its `ohmlab` values, set `agentPrincipal.gateway.enabled: true` and leave `service` out, and in each cluster's `argocd-agent` values set `agent.principal.port: 8445`.

## Giving the clusters the values repository

A remote cluster renders its apps itself, so it reads the repository of their values. A public one needs nothing. For a private one, the hub hands the access over: a repository Secret per project, labelled `argocd-agent: "true"`, goes to the cluster of that project. The examples write them from the hub's Vault, in `vso.vaultStaticSecrets` of the `ohmlab` values, so that the password is kept in one place. The hub reads it again every five minutes and passes a new one on.

Give a token or a deploy key that can only read that repository, and set it in Vault, where the seed left it empty:

```bash
read -rs TOKEN && export TOKEN   # paste it: it stays out of the shell's history
jq -n '{repositories: {instances: {username: "argocd", password: $ENV.TOKEN}}}' \
  | vault kv patch -mount=ohmlab platforms/production/core/argo-cd -
```

**The admins of a remote cluster can read whatever its Argo CD can**: all of that repository. It holds no secret, but it holds every instance's settings. When a cluster's admins must not see the others', give its instances a repository of their own (`valuesRepoURL` in `instance.yaml`), as [the service provider's example](30-service-provider.md#a-repository-per-customer) does.

## Adding a cluster

1. Commit the cluster to the instances repository:
   - on the hub, `clusters.<name>.agent: true`, [a project per tier](#projects-per-instance) and its repository Secret in the `ohmlab` values, and the cluster under `spokeClusters` in the `vault-operator` values, with `agent: true` and [its keys](40-remote-vault.md#pinned-keys-or-discovery);
   - the cluster's instances, with `destination.name: <name>`;
   - in the core tier of the instance that holds the cluster's layer, the apps `vault-operator` and `argocd-agent`. The hub knows one agent per cluster.
2. Run, with the kubeconfig contexts of both clusters:

   ```bash
   ohmlab cluster add <name> --cluster-context <context>
   ```

   It prints what the repository still lacks, the cluster's public keys filled in, and stops there. Commit that, let the hub sync, and run it again: it installs the agent and waits until everything is in place. [The cheat sheet](../07-cheat-sheet.md#remote-clusters) details its steps. An instance that takes its charts from a catalog bundle needs a checkout of the product at the same version (`product` in [the workspace file](../07-cheat-sheet.md#the-workspace-file), or `--product`), and one whose values are not in this repository needs `--values`, their `argocd-agent.yaml`.

From then on the cluster's Argo CD manages its agent too. The first app of a new project can take four minutes to start: it may arrive just before its project.

On a cluster that runs another Argo CD, for its tenants for instance, set `crds.install: false` there: the CRDs are the `argocd-agent` app's.

To repair a cluster, one built again included, run the same command. To let one go, `ohmlab cluster remove <name>`: deleting it from Git is not enough, as Vault's configuration only adds.

## From a token to the agent, and back

What runs on the cluster is adopted as it is, with no restart, in both directions.

To the agent: prepare the hub, then in one commit replace `clusters.<name>.server` by `agent: true`, and `destination.server` by `destination.name` in the cluster's instances and projects, and add what [a new cluster](#adding-a-cluster) needs. Run `ohmlab cluster add <name>`. Until it is done nothing is deployed to that cluster, and what runs there goes on. The command ends by telling how to delete the old account, which is cluster-admin.

Back to a token: create [the service account and its token](#a-fixed-token-instead), then revert that commit, `argocd-agent` app included. Keep the cluster in `spokeClusters`, without `agent: true`: its instances still read their secrets with it. Then end the agent's access, and delete its Argo CD, which would otherwise go on applying what it last received:

```bash
ohmlab cluster remove <name>
kubectl --context <context> -n argocd-system delete applications.argoproj.io,appprojects.argoproj.io --all
kubectl --context <context> delete namespace argocd-system
```

Keep that order: the projects are released by the Argo CD that the last command deletes, and the namespace would wait for them forever. No workload is deleted.

## Changing the agent's version

The principal refuses an agent of any other version than its own, to the patch, and an update reaches a cluster through its agent. So the clusters move first, while they are connected, and the hub last. In between they are cut off: they keep what they run in order, but get no change.

A catalog release can move both sides, as each has its version in its values. Keep that apart from the promotion of the release, so that the clusters are not cut off for as long as the promotion lasts:

1. Before you raise the catalog's version anywhere, pin the version that runs: `agentPrincipal.image.tag` in the hub's `ohmlab` values, and `agent.image.tag` in every cluster's `argocd-agent` values. Promote the release as usual.
2. Once every instance has it, remove the pins of the clusters. Each agent moves, and is then refused: `ArgocdAgentsAway` is expected. See that each has the new version:

   ```bash
   kubectl --context <context> -n argocd-system get deployment argocd-agent-agent \
     -o jsonpath='{.spec.template.spec.containers[0].image}{"\n"}'
   ```

3. Remove the hub's pin. The agents are back about a minute after its principal has restarted.

`check-agent-clusters.sh` says which agents a change disconnects, and refuses a hub ahead of one of its agents. If it happened all the same, nothing is needed on the clusters: set `agentPrincipal.image.tag` back to their version, let them move, then remove it. The check also refuses an Argo CD more than one minor version away from the hub's.

## When something is away

| What | Goes on | Stops, until it is back |
| --- | --- | --- |
| The hub, or the way to it | the apps, and their repair by the cluster's own Argo CD | changes from Git |
| The hub's principal | the same, and the hub's syncs of its own cluster | changes from Git on the clusters. The hub's UI is slow and shows no resource tree, for its own apps either |
| The hub's Vault | everything, for a week at least | then the agents, as their certificates run out. They come back by themselves after Vault |
| An agent that restarted | everything | a live view left open in the UI: reload the page |

**No workload is deleted by a hub that is empty, built again or wrong.** An Application that disappears from the hub disappears from the cluster, but what it deployed stays, as no Application carries the resources finalizer, and is adopted when the Application returns. To remove an app for good, delete what it deployed by hand.

**A hub built again** from a backup of its Vault has the same CA, and the agents come back by themselves. It has lost the list of the certificates it refuses, though, which is not in Vault: run `ohmlab rotate agent-certificates` again if you ever [replaced or blocked one](../07-cheat-sheet.md#replacing-secrets-after-a-leak) in the last 14 days, and `ohmlab cluster remove` for each cluster removed in that time or since the backup. With a new Vault, the CA is new: run `ohmlab cluster add` for each cluster.

[The alerts](../11-alerts.md#remote-clusters) cover an agent that is away, on either side, and a certificate that is not renewed.

## Projects per instance

The base projects allow the in-cluster server only. Each remote instance names projects of its own in `instance.yaml` (`projects.core`, `projects.tenant`), which the management instance's `ohmlab` values declare with `inherit`: a project that takes a base project's sources, whitelists and blacklists, with destinations of its own.

```yaml
projects:
  dev-tenant:
    enabled: true
    inherit: tenant
    name: dev-tenant
    destinations:
    - name: nonprod
      namespace: "dev-*"
```

Argo CD refuses any Application of the instance outside that cluster and those namespaces, on the hub and on the cluster. A cluster with an agent is listed by its `name`, one with a token by its `server`. Sources belong to the base project: a repository that only one instance reads goes in `extraSourceRepos` of `core` or `tenant`. `check-app-projects.sh` checks every enabled entry against its project before a change merges.

## Network paths

With an agent:

- **Each remote cluster to the hub's principal**, at `agentPrincipal.host`.
- **Each remote cluster to the values repository and the catalog**, over HTTPS.

With a token, **the core Argo CD to each API server**. With `networkPolicy.egressDeny` in the management instance's `ohmlab` values, allow the servers' addresses and port, for instance:

```yaml
networkPolicy:
  extraEgress:
  - name: remote-clusters
    rules:
    - to:
      - ipBlock:
          cidr: 198.51.100.10/32
      ports:
      - protocol: TCP
        port: 6443
```

With both:

- **Each remote cluster to the hub's Vault**, through its route and allowlist ([a remote Vault](40-remote-vault.md#reaching-the-hub)).
- **The hub's Vault to each managed cluster's issuer**, over HTTPS, where Vault discovers the cluster's keys.

## A fixed token instead

For a cluster too small for the agent. The hub's `ohmlab` values name its API server, and its instances and projects take `destination.server` with that URL:

```yaml
clusters:
  nonprod:
    server: https://nonprod.example.com:6443
vso:
  enabled: true
```

With `vso.enabled`, each becomes the Argo CD cluster Secret `cluster-<name>`, which the Vault Secrets Operator writes from the core Argo CD's own Vault path (the `ohmlab` app's: `<system mount>/platforms/<env>/core/argo-cd`), keys `clusters.<name>.bearerToken` and `clusters.<name>.caData`. Seed both empty on the hub, then set them from a service account on the cluster:

```bash
ctx=nonprod   # the cluster's kube context
kubectl --context "$ctx" -n kube-system create serviceaccount argocd-manager
kubectl --context "$ctx" create clusterrolebinding argocd-manager \
  --clusterrole cluster-admin --serviceaccount kube-system:argocd-manager
kubectl --context "$ctx" -n kube-system apply -f - <<'EOF'
apiVersion: v1
kind: Secret
metadata:
  name: argocd-manager-token
  annotations:
    kubernetes.io/service-account.name: argocd-manager
type: kubernetes.io/service-account-token
EOF
# The cluster's entry under clusters, the other clusters' kept.
vault kv get -mount=ohmlab -format=json platforms/production/core/argo-cd \
  | jq --arg t "$(kubectl --context "$ctx" -n kube-system get secret argocd-manager-token -o jsonpath='{.data.token}' | base64 -d)" \
       --arg ca "$(kubectl --context "$ctx" -n kube-system get secret argocd-manager-token -o jsonpath='{.data.ca\.crt}')" \
       --arg name "$ctx" \
       '{clusters: (.data.data.clusters + {($name): {bearerToken: $t, caData: $ca}})}' \
  | vault kv patch -mount=ohmlab platforms/production/core/argo-cd -
```

The service account is cluster-admin, as the instances deploy their cluster's layer, CRDs and webhooks included; the projects are what bounds the core Argo CD there. The token never expires: after a leak, delete the Secret `argocd-manager-token` on the cluster, which ends it, and do this again. The controller never overwrites a key once set, so the values stay.

### One server string per cluster

Applications, projects and `clusters` then name the cluster by its API server URL, and Argo CD and the checks compare those URLs as strings: give each cluster one, the same in every `instance.yaml`, project and `clusters` entry. Two strings for one cluster (`https://kubernetes.default.svc` and its external URL) would make it two clusters to `check-shared-clusters.sh`, which then could not see two of its instances collide.

## Managed clusters

A managed cluster comes with its CNI and its storage, so its layer runs neither `cilium`, `longhorn` nor `system-upgrade`:

- **Storage and scheduling:** some charts name the `longhorn` StorageClass or select nodes labelled `node-type: worker`, and a managed cluster has neither. Unset them, as the examples do: `vault.storage.raft.storageClass: ""` and `vault.nodeSelector: null` in `vault-operator`, `rustfs.storageclass.name: ""`, and `cnpg.cluster.affinity.nodeSelector: null` for each app's database. The volumes then take the cluster's default class.
- **Gateway API:** install its CRDs first, of the experimental channel, which Traefik needs. The bootstrap installs them on the core cluster only:

  ```bash
  version=v1.7.1   # GATEWAY_API_VERSION in the product's run.sh
  kubectl --context <context> apply --server-side \
    -f "https://github.com/kubernetes-sigs/gateway-api/releases/download/$version/experimental-install.yaml"
  ```

- **Certificates:** the Gateway's wildcard certificates need a DNS-01 issuer of the domain's DNS provider. Add it, under the name `letsencrypt-dns-prod`, to `clusterIssuers` in the `cert-manager` values of the instance that holds the cluster's layer ([an example](../../argo-cd/instances/_example/values/core/cert-manager.yaml)). If its solver needs a credential from Vault, seed it on the hub, declare it under `vso.vaultStaticSecrets` with `vso.vaultAuth.default.enabled: true` in the same values, and on a remote cluster add `cert-manager` to the instance's `apps` in `spokeClusters`.
- **Load balancer and client address:** Traefik's Service is a LoadBalancer, which the provider backs. Allowlists and anything else that reads the client's address need Traefik to see it: `externalTrafficPolicy: Local`, as the examples set, or PROXY protocol from a load balancer that hides it.
