# Alerts

What to do when an alert of this repository fires. Each one links here from its message in the `alerts` channel, along with the graph of what it measures, its dashboard, the logs and a form to silence it ([how they are sent](05-services.md#alerting)). The alerts of the bundled charts link to [runbooks.prometheus-operator.dev](https://runbooks.prometheus-operator.dev/) and to their own projects instead.

The commands assume the namespaces of the example instance.

## Databases

### CNPGWALArchivingFailing

A Postgres cluster failed to archive a WAL segment after its last success: a recovery cannot go past that point, and the WAL piles up on the primary's volume. The databases still work.

```sh
kubectl get objectstores.barmancloud.cnpg.io -A
kubectl logs -n <namespace> <cluster>-1 -c plugin-barman-cloud --tail=50
```

Usual causes: the store is down or full, the bucket's quota is reached, or the key was replaced and the Secret has not followed yet (within the hour).

### CNPGXIDWraparound

The oldest transaction of a database is over 300 million transactions old. Postgres stops accepting writes near 2.1 billion, so there is time. Look for what holds it back, then let autovacuum catch up:

```sh
kubectl exec -n <namespace> <cluster>-1 -c postgres -- psql -c "select pid, state, xact_start, left(query, 80) from pg_stat_activity where xact_start < now() - interval '1 hour' order by xact_start"
kubectl exec -n <namespace> <cluster>-1 -c postgres -- psql -c "select slot_name, active, xmin, catalog_xmin from pg_replication_slots"
```

End a forgotten transaction with `pg_terminate_backend(<pid>)`, and drop a replication slot nothing uses.

## CrowdSec

### CrowdsecLapiDown

The API every other part of CrowdSec talks to is down: nothing new is detected or banned. The bans the bouncers already hold last until they expire. Read the pod's events and logs; its database, in the same namespace, has to be up first.

### CrowdsecAgentDown

No access log is read, so no attack is detected. When the agent's log says `machine not found`, the API forgot it while it was down, and a restart of the container reuses the dead credentials. Delete the pod, so that a new one registers:

```sh
kubectl logs -n crowdsec deploy/crowdsec-agent --tail=20
kubectl delete pod -n crowdsec -l k8s-app=crowdsec,type=agent
```

### CrowdsecAgentBlind

The agent runs but has read no access log for 45 minutes. The logs go from Traefik to Alloy, to Loki, to the agent: look at Loki first, then at the agent's log for `loki is not available`. It is normal on a platform nobody visits.

### CrowdsecAgentNotReporting

The agent runs but the API does not hear from it, so what it detects goes nowhere. Do as for [CrowdsecAgentDown](#crowdsecagentdown); when the log does not say `machine not found`, look at the network policies between the two.

### CrowdsecBouncerNotPolling

The API runs but no Traefik asks it for the bans, so none applies. Look at Traefik's log for the CrowdSec plugin, and at the bouncer's key.

### CrowdsecCapiPullStale

The community blocklist is over 6 hours old. Local detection still works. Look for `capi` in the API's log, and at its way out to the internet.

### CrowdsecDecisionsDropped

CrowdSec detects more than it can record, so some attackers are not banned. Look at the CPU and memory of the agent and of the API: an attack in progress is the likely cause.

### CrowdsecGatewayEngineDown

Prometheus cannot reach the engine that runs on the gateway. Check the container there, then the port it publishes ([watching the gateway](05-services.md#watching-the-gateways-crowdsec)).

### CrowdsecGatewayCapiPullStale

The gateway's own copy of the community blocklist is over 6 hours old. The bans it holds still apply. Look at the engine's log on the gateway, and at the gateway's DNS.

### CrowdsecGatewayBouncerDown

Prometheus cannot reach the gateway's firewall bouncer. If it stopped, nothing is dropped at the entrance any more. On the gateway:

```sh
systemctl status crowdsec-firewall-bouncer
journalctl -u crowdsec-firewall-bouncer -n 50
```

### CrowdsecGatewayBlocklistEmpty

The gateway's bouncer runs but holds no address to ban. The engine there is down, or refuses the bouncer's key: its log says which.

## Runtime security

### FalcoDown

A node runs no working Falco, so nobody watches what happens on it. Look at the pod's events and at its init container, which loads the probe: a kernel without BTF is the usual cause.

### FalcoEventsDropped

A node makes more system calls than Falco reads, so a rule may have missed something. Raise the pod's CPU limit, or the buffer (`driver.modernEbpf.bufSizePreset`).

### FalcoOutputsDropped

Rules matched faster than Falco could report. The dropped events are lost: look at the rate of matches, and at the one rule that likely makes most of them.

### FalcoHighPriorityRule

A rule of the highest priorities matched: treat it as an intrusion until you know better. The logs hold the rule, the container and the command. Keep the pod for the investigation, and cut it off with a network policy rather than delete it.

## Admission policies

### KyvernoImageVerificationFailed

An image is not signed, not by whom it should, or could not be checked. In `Enforce` mode the pod was refused.

```sh
kubectl get policyreports -A
kubectl logs -n kyverno -l app.kubernetes.io/component=admission-controller --tail=100
```

An image you just built probably misses its signature. One you did not change deserves a closer look before you allow it.

### KyvernoAdmissionSlow

Kyverno takes over 2 seconds to answer, and every new pod waits for it. Look at the CPU and memory of its admission controllers, and at the registry the image signatures come from.

### KyvernoPolicyDenials

A policy refused a request. Nothing is broken by itself: the resource's events name the policy and the reason, and its owner tries again once the resource complies.

## Volumes

### OhmlabLonghornBackupTargetUnavailable

Longhorn cannot reach its backup store: no volume is backed up, and none can be restored. Check the target in Longhorn's UI (URL and Secret), the store's pods, and the network policies between Longhorn's managers and the store.

### OhmlabLonghornBackupStale

A volume that is backed up every day has had no backup for longer than it should. Check that the volume still bears the label of its recurring job's group, then the job itself in Longhorn's UI:

```sh
kubectl get volumes.longhorn.io -n longhorn-system --show-labels
kubectl get backups.longhorn.io -n longhorn-system --sort-by=.metadata.creationTimestamp | tail
```

## Controller

### OhmlabControllerDown

The controller does not run. Vault, the stores and the apps keep working; new secrets, buckets and claims wait for it.

```sh
kubectl get pods -n ohmlab-system
kubectl logs -n ohmlab-system deploy/ohmlab-controller-vault --previous
```

### OhmlabObjectNotReady

An object has not reached the state it declares. Its conditions say why:

```sh
kubectl get vaultseeds,s3buckets -A
kubectl describe vaultseed -n vault-operator-system <name>
```

| Reason | What it means |
| --- | --- |
| `RefPending` | It waits for another path to be filled. |
| `BackendUnavailable`, `Forbidden` | Vault or the store is down, or refuses. |
| `OwnedByAnother` | Another object already holds the path or the key. |
| `InvalidSpec`, `RefCycle` | It cannot work as written: change its spec. |

For a certificate, read its events: a workload it lists is missing, or the certificate is not issued yet.

### OhmlabReconcileStale

A target has completed nothing for more than three rounds. Its backend is probably unreachable or refuses the login; the controller's log says which.

### OhmlabBackendErrors

Requests to Vault or to a store fail. Check that Vault is unsealed and that the store answers. For the `certificates` target, the Kubernetes API or its admission policy refused an update: read the controller's log.

### OhmlabBackendForbidden

The controller's role does not allow something an object asks for, such as a Vault path outside `platforms/`. Fix the object, or widen the role on purpose.

### OhmlabWriteLoop

The controller writes the same data again and again, so something else keeps undoing it. Set `observeOnly` on the target to stop it, then find the other writer in Vault's audit log.

### OhmlabRestartLoop

A workload was restarted more than twice in an hour. Something removes the annotation the controller sets, or the certificate is issued over and over:

```sh
kubectl get <kind> -n <namespace> <name> --show-managed-fields -o yaml | grep -A3 manager:
kubectl describe certificate -n <namespace>
```

### OhmlabCRDRevisionMismatch

The installed resource definitions and the controller's image come from two versions. Sync both to the same release of the catalog; until then, do not use a field the older one does not know.

## Remote clusters

The hub's side of [the clusters it deploys to](07-cheat-sheet.md#remote-clusters) through an agent, and the agent's. A cluster that is cut from its hub keeps running, and its own Argo CD keeps repairing it: only changes wait.

### ArgocdAgentPrincipalDown

The principal, which every agent calls, does not run. The hub's UI shows no resource tree either, of any application, since it reads its cache through the principal:

```sh
kubectl get pods -n argocd-system -l app.kubernetes.io/name=argocd-agent-principal
kubectl get events -n argocd-system --field-selector reason=FailedMount
kubectl get vaultpkisecrets -n argocd-system
```

A pod that waits for a volume waits for its certificates: look at Vault first. The agents come back by themselves, about a minute after it.

### ArgocdAgentsAway

Fewer agents are connected than the hub declares in `clusters`. The principal's log names those that come and go, and the last one that left is the one to look at:

```sh
kubectl logs -n argocd-system deploy/argocd-agent-principal --since=1h | grep -iE 'connect|reject|fail'
```

A refusal gives the certificate's fingerprint, and the list of the refused ones says whose it is: `kubectl get configmap -n argocd-system argocd-agent-tls-blocklist -o yaml`.

A cluster declared a moment ago has no agent yet: install it with `ohmlab cluster add <name>`. For one that was there, run the same command: it says what is missing between the two, and repairs what it can. A cluster that is gone for good leaves the hub with `ohmlab cluster remove <name>`.

### ArgocdAgentHubUnreachable

Seen from the cluster: its agent is not connected, or does not run. When every cluster says so, look at the hub first ([ArgocdAgentPrincipalDown](#argocdagentprincipaldown)).

```sh
kubectl get pods -n argocd-system -l app.kubernetes.io/name=argocd-agent-agent
kubectl logs -n argocd-system deploy/argocd-agent-agent --tail=30
```

Usual causes: the hub's name or port is out of reach from there, the certificate ran out or was refused after `ohmlab rotate agent-certificates --block-only`, or the agent and the principal are two versions. `ohmlab cluster add <name>` checks all three from your computer.

### ArgocdAgentCertificateNotRenewed

Vault has refused a certificate for an hour. Nothing is cut yet: an agent's certificate is renewed a week before it runs out, the principal's a month before. The object says why:

```sh
kubectl get vaultpkisecrets -n argocd-system
kubectl describe vaultpkisecret -n argocd-system <name>
```

On a remote cluster, `permission denied` means that the cluster was removed from the hub: `ohmlab cluster add <name>` tells what to commit to have it back.

### ArgocdAgentVaultLoginFailing

The Vault Secrets Operator has not been able to log in to Vault for an hour, so it cannot renew the agents' certificates. The certificate's own object looks fine meanwhile, and only the operator's log says why:

```sh
kubectl logs -n vault-operator-system -l app.kubernetes.io/name=vso -c manager --since=15m --tail=-1 | grep -i error
```

On the hub, the login can be another app's: the log names the object. On a remote cluster, there is only the agent's:

- `no known key successfully validated the token signature`: the cluster signs with other keys than the ones Git pins, as when it is built again. `ohmlab cluster add <name>` prints the ones to commit.
- `permission denied`: the cluster was removed from the hub.
- No answer: the hub's Vault is sealed, or out of reach from there.

## Object storage

### OhmlabStoreFilling

A store's volume is more than 75% full. Expand it while it runs, or lower a quota. When the quotas should have kept it from filling, compare them with what the volume holds.

### OhmlabStoreFull

A store's volume is more than 85% full. A full store refuses every write, backups included: expand the volume now. The apps keep running meanwhile.

### OhmlabBucketNearQuota

A bucket is above 80% of its quota, after which its store refuses new objects. Either what should delete old objects has stopped, or the quota is too small.

### OhmlabStorageOvercommitted

The quotas of a store's buckets add up to more than 80% of its volume: together they could fill it. Expand the volume and the store's declared capacity, or lower a quota.

### RustFSMetricsAbsent

A store has sent no metrics for 15 minutes. If its pod runs, follow the way they take: the store pushes them to Alloy, which hands them to Prometheus. An `extraEnv` list of your own must keep the `RUSTFS_OBS_ENVIRONMENT` entry.

## Backups

### OhmlabPostgresBackupStale

A database has had no full backup for over 26 hours. A point-in-time recovery still works from the last one as long as the WAL is archived.

```sh
kubectl get backups.postgresql.cnpg.io -n <namespace> --sort-by=.metadata.creationTimestamp | tail -3
kubectl logs -n <namespace> <cluster>-1 -c plugin-barman-cloud --tail=50
```

### OhmlabWALArchivingFailing

The same failure as [CNPGWALArchivingFailing](#cnpgwalarchivingfailing), seen on the clusters whose backups the platform's claims set up.

### OhmlabVaultSnapshotStale

Vault has had no snapshot for over 26 hours. Look at the last job:

```sh
kubectl get jobs -n vault-operator-system
kubectl logs -n vault-operator-system job/<name>
```

### OhmlabReplicaStale

The copy to the cloud has not succeeded for over 7 hours. The last job's log names the cause: a bucket that is missing or that shrank a lot, a missing Secret, or the provider's answer. When a bucket shrank, find out why before you allow it ([the replica](10-object-storage.md#new-passwords)). It can also fire while `ohmlab rotate replica-passwords` copies everything again.

## Metrics

### PrometheusSeriesBudget

Prometheus holds more series than planned, and its memory follows. Find the job that grew, then drop what no dashboard or alert reads:

```promql
topk(10, sum by (job) (scrape_samples_post_metric_relabeling))
```

### ScrapeSampleLimitHit

A target exposes more series than its limit, so all of its metrics are refused. `up == 0` finds it. Raise its `sampleLimit` on purpose, or drop series.

### ScrapeNearSampleLimit

A target is above 80% of its limit, after which all of its metrics would be refused. Raise its `sampleLimit` on purpose, or drop series.

## Access

### TeleportDegraded

A Teleport process has been recovering or degraded for 5 minutes. Existing sessions may go on while new ones fail. Read its log for errors about its storage or its certificates:

```sh
kubectl logs -n teleport-system deploy/teleport-auth --tail=100
```
