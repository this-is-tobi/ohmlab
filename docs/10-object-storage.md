# Object storage

Apps get the object storage they need from claims. The catalog lists each app's claims, such as a bucket for its Postgres backups. An instance names its stores in `instance.yaml`, and the ohmlab controller's storage target makes each bucket, a key confined to it and the app's Vault record ([08-controller.md](08-controller.md#object-storage-s3bucket)). Backups come first: today, the Postgres clusters of the CNPG apps and Vault's snapshots.

```mermaid
flowchart LR
    inst[instance.yaml<br/>storage]
    im[instance-manager]
    claims[storage-claims<br/>S3Buckets]
    apps[apps' Applications<br/>storage values]
    ctl[ohmlab-controller<br/>storage target]
    store[(RustFS store)]
    vault[(Vault records)]

    inst --> im
    im -->|per tier| claims
    im -->|merged by name| apps
    ctl -->|watches| claims
    ctl -->|buckets, users, keys| store
    ctl -->|one record per app| vault
    apps -->|read their record| vault
    apps -->|back up to| store
```

## Stores and roles

A store is a RustFS app of the catalog, run as an entry of `core.yaml` and declared in `instance.yaml`'s `storage.stores`. Each role names the store its claims go to: `backups`, and `data` for app data. A role without a store leaves its claims out; while no role names a store, nothing of this renders.

The store runs in the same cluster as the apps it serves, on that cluster's disks. A backup there survives the loss of an app, a database or a volume, not the loss of the cluster: for that, a store can keep an encrypted copy in a cloud S3 ([cloud replica](#cloud-replica)).

The backups store is a RustFS of its own, apart from a RustFS that users reach. It is admin only: no console, no route, no SSO. Only the controller's storage target and the pods of each claim reach its S3 API.

The claims' quotas add up to at most 80 % of the store's size, so that a store never fills before its buckets reach their quotas. CI fails a render above it (`scripts/ci/check-storage-quotas.sh`), and `OhmlabStorageOvercommitted` watches it on the cluster.

## Declaring a store

The example instance carries every piece, commented or disabled ([argo-cd/instances/_example](../argo-cd/instances/_example/)):

1. An entry in `core.yaml`, after the controller: `app: rustfs-backups`, `chart: rustfs`, `releaseName: rustfs`, `namespace: rustfs-backups`.
2. Its values, `values/core/rustfs-backups.yaml`: `store.enabled: true` (below), TLS on, the console off, no route, its own Vault role and record (`rustfs-backups`), no OIDC secret, its network policy, and the labels that put its volumes in Longhorn's `trim` group, out of the daily snapshots.
3. Its root keys, seeded by the `vault-operator` values at `<ohmlab mount>/platforms/<env>/core/<app>`, key `admin` (`accessKey`, `secretKey`). The store reads them, and so does the storage target, which needs no copy in a Secret.
4. The store in `instance.yaml`:

   ```yaml
   storage:
     stores:
       rustfs-backups:
         app: rustfs-backups          # its entry in core.yaml
         namespace: rustfs-backups
         endpoint: https://rustfs-svc.rustfs-backups.svc:9000
         region: us-east-1            # default; set on the store as well
         size: 50Gi
         storageClass: ""             # empty: the app's own
     backups: rustfs-backups
   ```

   From it, the instance-manager sizes the store's volume and sets its region, gives the controller's storage target the store, and gives `vault-operator` the policy and role of that target.

   A store that a claim of the nodes themselves uses ([etcd snapshots](#etcd-snapshots)) also sets `hostAccess`: `sources`, the nodes' addresses as the store's pods see them (CIDRs: with Cilium, whose pod CIDR host traffic leaves from, its `cluster-pool-ipv4-cidr`), and `clusterIP`, a free address of the service CIDR for a second Service of the store, `rustfs-host`, which only the nodes use. The store's NetworkPolicy then admits `sources` on the S3 port, for the tiers whose claims are `hostAccess` ones.

   The store's Application can appear, and sync, a few seconds before its ApplicationSet carries that wiring, and a volume's class and size cannot change once created. With `store.enabled: true`, the store's chart does not render until the wiring arrives (`store.wired`), so its first sync waits for it instead of creating the volume from the chart's defaults. The instance checks render each store a second time without its wiring, as that first sync would, and fail when it still renders (`scripts/ci/render-instance.sh`).
5. The internal CA in `ohmlab-system`: trust-manager's `targetNamespaces` lists it, since the storage target verifies the store with that CA.
6. The store's namespace in Kyverno's `exceptionNamespaces`, under `rustfs-init-step-limits`, as for any RustFS outside its default namespace ([security policies](05-services.md#security-policies)).

## Claims

The catalog's registry is `storage.claims` in the [instance-manager's values](../argo-cd/apps/instance-manager/values.yaml): per app, each claim's role, quota, wiring and client pods, and whether those pods get an egress policy to the store (`networkPolicy`, below). Today:

| App | Claim | Quota | Wiring |
| --- | --- | --- | --- |
| crowdsec | `pg` | 5Gi | `cnpg` |
| mattermost | `pg` | 4Gi | `cnpg` |
| coder, gitea, harbor, keycloak, mlflow, outline, prometheus-stack, sonarqube, vaultwarden | `pg` | 2Gi | `cnpg` |
| k3s | `etcd` | 4Gi | none: the servers upload ([etcd snapshots](#etcd-snapshots)) |
| longhorn | `volumes` | 10Gi | `longhorn` |
| vault-operator | `vault` | 3Gi | `backup-utils` |

`instance.yaml` overrides any field of a claim, and `enabled: false` turns it off:

```yaml
storage:
  claims:
    gitea:
      pg: {quota: 3Gi}
    sonarqube:
      pg: {enabled: false}
```

`storage.claimDefaults` holds what a claim takes unless it sets it: `access: readWrite`, versioning on, noncurrent versions kept 7 days.

For each tier, the instance-manager renders an Application `<instance>-storage-<tier>` of the [storage-claims chart](../argo-cd/apps/storage-claims/). It holds one `S3Bucket` per claim of the tier's enabled apps, in `ohmlab-system`, with `deletionPolicy: Retain`: disabling an app leaves its bucket, its data and its record. A bucket is named `<mount>-<app>-<claim>`, where the mount is the tier's: `ohmlab` for the core tier and the instance's (`names.vaultMount`) for the tenant tier. It holds 3 to 63 characters, and the render fails on a longer one: shorten the instance's name or set `names.vaultMount`. The name leaves the record's env and scope out, so two platforms on one mount and one store would want the same bucket; the older claim keeps it ([08-controller.md](08-controller.md#object-storage-s3bucket)).

An enabled claim gives its app, in the Application's inline values:

- `global.ohmlab.storage.<claim>`: `enabled`, `bucket`, `endpoint`, `region` and `pathStyle`;
- its wiring: `cnpg` turns the CNPG cluster's backups on with the store's endpoint, the bucket and the store's CA, and its monitoring, whose PodMonitor the backup alerts read (the Prometheus Operator's CRDs must exist); `backup-utils` turns the Vault snapshot job on; `longhorn` sets Longhorn's default backup target to the claim's bucket (`backups.target`) and the app renders the Secret of the claim's key.

The app's key is in its record, `<mount>/platforms/<env>/<scope>/<app>/s3`, one key per claim holding `accessKey`, `secretKey`, `endpoint`, `region`, `pathStyle`, `bucket` and `ca`. The storage target writes it, and the app's VaultStaticSecret reads it.

The claims chart also renders the store's NetworkPolicy, `ohmlab-storage-<tier>` in the store's namespace. It admits each claim's pods (`clients` is their labels, or a list of them for an app whose pods are of several kinds, as Longhorn's managers and instance managers) and, from the core tier, the storage target, on the S3 port: a store with no policy of its own admits no one else. With `storage.networkPolicies: true`, it renders as well the egress policies from each claim's pods to the store, for an instance whose apps deny egress by default (`networkPolicy.enabled`). On a pod that no other egress policy selects, the claim's would deny the rest of its egress, DNS and the API server included: it is off by default, and CI fails a render where a claim's egress policy would be the only one of its pods (`scripts/ci/check-storage-egress.sh`). A claim whose app keeps its namespace's egress open needs no such policy, its pods reach the store anyway: `networkPolicy: false` on the claim leaves it out. The registry sets it for prometheus-stack, whose chart never denies egress.

## Rolling out

A consumer never comes before its record: the barman-cloud plugin's pre-reconcile hook blocks a Postgres cluster whose backup Secret is empty. Three steps, each checked before the next:

1. The records. The store, its seed, `storage` in `instance.yaml` with `wireConsumers: false`, and the controller's storage target with `targets.storage.observeOnly: true` in the `ohmlab-controller` values. The target needs egress to Vault, like the vault target. Each `S3Bucket` reports `Drifted` (reason `ObserveOnly`), and `ohmlab_planned_changes` counts what a live run would do.
2. Live. `observeOnly: false`: each `S3Bucket` goes `Ready`, and its bucket, user and record exist.
3. The consumers. `wireConsumers: true`, and any `cnpg.backups` of the apps' own values removed: the claims set them now. A Postgres cluster created with its backups wired starts with the barman-cloud sidecar. One that already runs restarts each instance to add it, its primary in place: CNPG cannot switch over first, since demoting the primary archives its WAL through the sidecar it still lacks. Its database then refuses new connections while its clients keep theirs open, up to the cluster's `smartShutdownTimeout` (180 s by default), and is down until the new pod has its volume and starts: several minutes on slow disks. The base backup its ScheduledBackup takes at once (the cluster chart always sets `immediate`) fails while the instances roll, and a failed backup is not retried: the first one is the daily one, and `OhmlabPostgresBackupStale` goes pending, then fires an hour later. Take one once the cluster is healthy: `kubectl cnpg backup <cluster> -n <namespace> --method plugin --plugin-name barman-cloud.cloudnative-pg.io`.

## Backups

- **Postgres.** Each CNPG app backs up with the barman-cloud plugin: WAL continuously, and a base backup every day, five minutes apart from 20:00 UTC (crowdsec 20:00, gitea 20:05, keycloak 20:10, mattermost 20:15, prometheus-stack 20:20, outline 20:25, harbor 20:30, sonarqube 20:35, mlflow 20:40, vaultwarden 20:45, coder 20:50). They are kept 30 days, gzip-compressed. The ObjectStore syncs before the cluster. Base backups run on the primary (`cnpg.backups.target: primary`): one taken on a standby is restorable only once the primary switches its WAL segment, which a quiet database may not do for hours. An app with a large database can set `prefer-standby` to keep the base backup's reads off its primary; its newest backup then becomes restorable only at that switch.
- **Vault.** A raft snapshot every day at 22:00 UTC (CronJob `backup-vault-snapshot` in vault-operator's namespace), kept 30 days. The job logs in as the ServiceAccount `vault-backup`, whose role reads the snapshot and nothing else, with a projected token, and verifies the TLS of Vault and of the store.

- **Longhorn volumes.** The `volumes` claim is Longhorn's default backup target. Nothing is backed up until a volume joins a group with a `task: backup` recurring job (`backups.recurringJobs` in the app's values): label the volume `recurring-job-group.longhorn.io/<group>=enabled`, or give its StorageClass `recurringJobGroups` for volumes created from now on. Back up what holds files that exist nowhere else (Git repositories, a mail store, recordings): databases and Vault have their own backups above, and Prometheus and Loki can be rebuilt. A backup is block-based, so the first one of a volume copies every block it ever wrote; size the claim's quota for that, then for the changes of the days it keeps.

- **etcd.** Every server's snapshots, uploaded by k3s itself: [etcd snapshots](#etcd-snapshots).

A noncurrent object version expires after the claim's `noncurrentDays`. RustFS, as S3, rounds a due time up to the next midnight UTC, so a version goes between N and N+1 days.

## etcd snapshots

k3s takes an etcd snapshot on every server, every 12 hours, and keeps 5 of them on its disk. That is the cluster's state: every object, Secrets included, and the only way back from a lost control plane. With the `etcd` claim of the `k3s` app, each server also uploads its snapshots to the backups store, and the store's cloud replica carries them off the cluster, encrypted. Snapshots never go to a cloud bucket directly: they hold every Secret in clear.

Four pieces, which CI keeps agreeing (`scripts/ci/check-etcd-snapshots.sh`):

1. The store's `hostAccess` ([declaring a store](#declaring-a-store)): the store's NetworkPolicy admits the nodes, and a second Service gives them one fixed address. A node cannot resolve the cluster's names and its address is not a pod's, so neither the name nor the policy would otherwise reach the store.
2. The `k3s` app, enabled in `core.yaml` (namespace `kube-system`): a VaultStaticSecret writes `k3s-etcd-s3` there from the claim's record, in the form k3s reads (`etcd-s3-endpoint`, its CA, the keys, the bucket, the region, path-style addressing and a retention of 15). It has a service account and a Vault role of its own: Cilium's is `vso` in the same namespace.
3. The inventory (`k3sEtcdS3: true`, `k3sEtcdS3IP` the store's `hostAccess.clusterIP`): the servers start with `--etcd-s3 --etcd-s3-config-secret k3s-etcd-s3`, and their hosts file maps the store's name, the one its certificate carries, to that address. The unit changes only once the flag is on, so no other instance restarts.
4. Retention. k3s counts the snapshots of all servers together in S3 (5 per server locally), so the Secret sets 15, for three servers; set `etcd-s3-retention` in the app's values to match the number of yours. A snapshot weighs about 90 MB, and three servers delete 6 a day past that retention: the claim keeps what k3s deleted for one day (`noncurrentDays: 1`, not the default week) and its quota is 4Gi, which holds the 15 and about as many versions again.

Rolling it out, in this order, each step checked before the next:

1. The store's `hostAccess` and the app, merged and synced: the Secret `k3s-etcd-s3` exists in `kube-system`, with its keys filled. A server that starts before it only logs a warning and keeps its local snapshots.
2. The inventory's variables, then the servers one at a time (the play restarts k3s on each, `serial: 1`): take one snapshot by hand on the first, `k3s etcd-snapshot save`, and look for it in the bucket (`etcd-snapshot-<node>-<timestamp>`) before going on.
3. The replica carries the bucket with the next hourly run.

A snapshot that fails to upload leaves an `ETCDSnapshotFile` whose `status.error` says why, and an event; the local copy is kept either way. These objects stay, so look for the newest one with `readyToUse: true`. No alert reads them yet.

Restoring from the cloud copy, on a new cluster: copy the bucket back with the replica's own remotes (`rclone copy crypt:<the etcd bucket> <a directory on a server>`, step 3 of [restore from the replica](#restore-from-the-replica); the objects there are ciphertext), then start the first server from one snapshot with `k3s server --cluster-reset --cluster-reset-restore-path=<file>`. Nothing of it needs the servers' S3 settings, which would not exist yet. Not drilled yet.

## Alerts

With the storage target on:

| Alert | Fires when | Look at |
| --- | --- | --- |
| `OhmlabPostgresBackupStale` | a cluster's newest base backup is more than 26 hours old, for 1h | its ObjectStore's status, the `plugin-barman-cloud` sidecar of its pods |
| `OhmlabWALArchivingFailing` | a cluster's last WAL archive attempt failed after its last success, for 15m | the same |
| `OhmlabVaultSnapshotStale` | the snapshot job has not succeeded in 26 hours (counted from its creation if it never did), for 30m | the logs of its last Job |
| `OhmlabLonghornBackupTargetUnavailable` | Longhorn's backup target has been unavailable for 30m | the target's page in Longhorn's UI, the `longhorn-s3` Secret, the egress policies of its managers and instance managers |
| `OhmlabLonghornBackupStale` | a volume's newest backup is more than 26 hours old (one that never had a backup is not in a group and stays quiet), for 15m | the volume's group label, its RecurringJob |

The store's own alerts (`OhmlabStoreFilling`, `OhmlabStoreFull`, `OhmlabBucketNearQuota`, `OhmlabStorageOvercommitted`) are in [08-controller.md](08-controller.md#metrics-and-alerts).

## Restoring

Neither runbook has been drilled on a cluster yet; CI renders the Postgres one (`scripts/ci/test-cnpg-backups.sh`).

**Postgres.** A cluster restores into a new cluster of the same name, from its claim's ObjectStore: keep the claim on. The old cluster must be gone first, lost with its volumes or deleted by hand for a point-in-time restore (deleting a CNPG Cluster deletes its volumes). Then, in the app's values, point the cluster at the backups and sync:

```yaml
cnpg:
  mode: recovery
  recovery:
    method: plugin
    clusterName: <app>-pg-cluster                # the server name of the backups
    pluginConfiguration:
      name: barman-cloud.cloudnative-pg.io
      parameters:
        barmanObjectName: <app>-pg-cluster-backups   # the claim's ObjectStore
    objectStore:
      create: false                              # use that ObjectStore as it is
    secret:
      create: false                              # and its credentials
    pitrTarget:
      time: ""                                   # RFC 3339; empty: replay every WAL
  cluster:
    plugins:
    - name: barman-cloud.cloudnative-pg.io
      parameters:
        serverName: <app>-pg-cluster-2           # no archive in the bucket under it yet
```

The new cluster starts from the newest base backup before the target and replays the WAL after it. It archives under a server name of its own, so its WAL never mixes with the history it came from. Keep both in the values: the bootstrap runs only when the cluster is created, and a later restore takes the last server name as `clusterName`.

**Vault.** A snapshot opens only with the unseal keys of the Vault that took it, as they were then (after a rotation, [the bundle carries the older ones](#break-glass-bundle)): keep them outside the cluster, never in the store. Take the newest snapshot from the `vault` claim's bucket with its record's key, then, on that Vault with a root token, `vault operator raft snapshot restore -force <snapshot>`, and unseal with those keys.

## Cloud replica

A store can keep a copy of its buckets in a cloud S3, so that its backups outlive the cluster. Every hour from 05:40 to 23:40 UTC (never during 00:30-05:00: the volume snapshots and the k3s upgrade window), a job copies each bucket whose claim has `replicate: true` (every backups claim of the catalog) into `<bucket>/<instance>/` of one cloud bucket. It goes through rclone's `crypt` remote: the provider holds encrypted contents and encrypted names only, and the passwords never leave the cluster and the [break-glass bundle](#break-glass-bundle).

```mermaid
flowchart LR
    ctl[storage target]
    rec[(the store's record<br/>key replicator)]
    job[replica job<br/>rclone + crypt]
    store[(RustFS store)]
    cloud[(cloud bucket<br/>versioned)]

    ctl -->|read-only user over<br/>the replicated buckets| store
    ctl -->|its key, the bucket list| rec
    rec --> job
    store -->|read| job
    job -->|ciphertext| cloud
```

The storage target keeps one read-only user per store, `ohmlab-replicator-<store>`, over the buckets that replicate, and writes its key and the bucket list into the store's own record ([08-controller.md](08-controller.md#the-replicator)). The job reads that key, the cloud key and the crypt passwords from Vault. It compares the listings' modification times (`--update --use-server-modtime`), so a run costs no request per object.

A bucket that holds less than half of the objects its replica holds fails the run instead of copying: a store rebuilt empty, or refilled with a few new WAL files after a lost volume, never turns its replica's backups into delete markers. A producer prunes far less than half at a time. When a bucket shrinks on purpose, `replica.allowShrink: true` in the store's values lets it through; set it back once that run has succeeded. A bucket missing from the store, or a replica that cannot be listed, fails too. Any failed bucket fails the run while the others still copy.

### Turning it on

1. **The cloud side**, at the provider, by the owner. Any S3 works. The same five rules apply everywhere:
   1. One bucket for the instance, with versioning on. Its name is global at most providers.
   2. A lifecycle rule that expires noncurrent versions after 30 days, and incomplete multipart uploads after a day.
   3. A key of its own for the job, which can list, read, write and delete objects, and nothing else: no deleting a version, no lifecycle, versioning or policy change. A cluster that is taken over then cannot erase its own history faster than the lifecycle does.
   4. The owner's own access kept, to manage the bucket.
   5. The key written into Vault, at `<ohmlab mount>/platforms/<env>/core/<store app>/replica`, as `accessKey` and `secretKey`. The instance seeds that path with two empty placeholders; what you write there is never overwritten.

   On Scaleway, a bucket policy allows only what it lists ("Deny statements are therefore useless", version `2023-04-17`), and the job's IAM application needs Object Storage read and write in the project as well. The bucket policy gives the owner's user everything and the application exactly eight actions:

   ```json
   {
     "Version": "2023-04-17",
     "Statement": [
       {"Sid": "owner", "Effect": "Allow", "Principal": {"SCW": "user_id:<owner user id>"},
        "Action": "*", "Resource": ["<bucket>", "<bucket>/*"]},
       {"Sid": "replica", "Effect": "Allow", "Principal": {"SCW": "application_id:<application id>"},
        "Action": ["s3:ListBucket", "s3:ListBucketMultipartUploads", "s3:GetBucketLocation",
                   "s3:GetObject", "s3:PutObject", "s3:DeleteObject",
                   "s3:AbortMultipartUpload", "s3:ListMultipartUploadParts"],
        "Resource": ["<bucket>", "<bucket>/*"]}
     ]
   }
   ```

   Check it with the application's key: deleting an object version must answer `AccessDenied`. On AWS S3 the same rules are an IAM policy for the key plus a bucket policy that denies `s3:DeleteObjectVersion`, `s3:PutLifecycleConfiguration`, `s3:PutBucketVersioning` and `s3:PutBucketPolicy` to it.
2. **The store's `replica`** in `instance.yaml`, first as a dry run:

   ```yaml
   storage:
     stores:
       rustfs-backups:
         # ...
         replica:
           endpoint: https://s3.fr-par.scw.cloud
           region: fr-par
           bucket: <bucket>
           provider: Scaleway       # rclone's S3 provider; Other by default
           storageClass: ""         # empty: the provider's default
           dryRun: true             # lists what each run would copy, copies nothing
           bwlimit: 4M              # rclone's --bwlimit, bytes per second
           extraArgs: []            # more rclone flags, for example --size-only
   ```

   From it, the instance-manager gives the storage target the store's replicator, `vault-operator` the VaultSeed that generates the two crypt passwords once (`…/<store app>/replica-crypt`), and the store's app the job. That path also names the prefix the passwords belong to: empty for the first ones, which use `<instance>`. Its log lists, per bucket, what a live run would copy, which also proves the store's TLS, the cloud's TLS and the listing.
3. **Live**: remove `dryRun`. The first run copies every replicated bucket; if it takes longer than the job's 50 minutes, the next runs carry on where it stopped. Then [make the break-glass bundle](#break-glass-bundle).

The job's settings in the store's values: `replica.schedule`, `transfers`, `checkers`, `allowShrink`, `resources` and `egress` (TCP 443 to public addresses, rendered where the namespace denies egress). The job's ConfigMap, `<release>-replica`, holds its script and the settings a restore needs; it carries the label `ohmlab.fr/replica: "true"`.

| Alert | Fires when | Look at |
| --- | --- | --- |
| `OhmlabReplicaStale` | the replica job has not succeeded in 7 hours (counted from its creation if it never did), for 15m; the job runs at most 6 hours apart | the logs of its last Job: a bucket missing from the store or that it refused to shrink, a missing Secret, the cloud's answer |

### New passwords

`ohmlab rotate replica-passwords` ([07-cheat-sheet.md](07-cheat-sheet.md#replacing-secrets-after-a-leak)) replaces a replica's crypt passwords. rclone cannot read a name encrypted with others, so new passwords come with a new prefix, `<instance>-<date>`, in one write to Vault, and the job copies everything again under it. The old copy stays until the new one is complete, then the command deletes it. It refuses while the new copy holds less than half of the old one's objects in any bucket, or when the replaced passwords do not open every object of the old copy.

Before any of this, the job runs once with the passwords in use. If that fails, nothing changes: the store may have lost data that the replica still holds, and a copy under a new prefix would not notice. So look at the store before you set `replica.allowShrink`, which lets both that run and the deletion through.

- The copy often needs more than the job's 50 minutes. The command then stops and says so, and the hourly job goes on. Run the command again once a job has completed: it deletes the old copy. `OhmlabReplicaStale` may fire until then.
- The cloud bucket holds both copies for a while, and the old one for 30 more days as noncurrent versions, which the replaced passwords still open. The job's key cannot delete those. To end them sooner, delete the versions under the old prefix with the owner's access at the provider, and only once the new copy is complete: until then they are the only backup outside the cluster.
- A bundle made in between holds both copies: the one in use, and the one it replaces under `previous`, with its own shell lines.
- `replica.extraArgs` applies to the copies, not to the deletion, where a filter would leave objects behind.
- From then on, use no older CLI than the one that did it, on any computer, and do not go back to an older catalog. Those that know no such prefix keep the first one: the CLI writes it in the bundle, and the job copies everything there again.

### Break-glass bundle

A rebuild needs a few secrets the cluster cannot keep for itself, since they are what open its backups. They never go to a store, encrypted or not:

- each replica's crypt passwords: without them the replica cannot be read;
- each replica's cloud key;
- Vault's unseal keys and root token: a Vault snapshot opens only with the unseal keys of the Vault that took it;
- the k3s server token, on a self-hosted k3s cluster: an etcd snapshot restores only with it. k3s's `secrets-encryption` is off, so there is no encryption config to keep.

`ohmlab storage break-glass` collects them into one YAML document, for a password manager ([07-cheat-sheet.md](07-cheat-sheet.md#ohmlab-cli)): `--output` writes a new file only you can read; delete it once stored. Each replica comes with the shell lines that set its rclone remotes, `replica` (the cloud bucket) and `crypt` (its decrypted view). Make the bundle again after a change of the crypt passwords, the cloud key, Vault's unseal keys or the k3s token. After a leak, [`ohmlab rotate`](07-cheat-sheet.md#replacing-secrets-after-a-leak) replaces what can be and writes the new bundle.

A Vault snapshot taken before its unseal keys were replaced still needs the old ones. The bundle carries them under `previousUnsealKeys`, one set per rotation with the time it was `rotated` and a `keepUntil`, 60 days later: a snapshot lives 30 days in the store, then 30 more as an old version on the replica. To open one, use the oldest set rotated after the snapshot was taken, or `unsealKeys` when there is none. The cluster keeps those sets too, beside the keys in use, until the first rotation after they expire.

An etcd snapshot needs the k3s token of its day in the same way. The bundle `ohmlab rotate` writes carries the token it replaced under `k3s.previousTokens`, with the same two dates. The cluster does not keep it, so a bundle made later lacks it: keep that one for the 60 days.

### Restore from the replica

Not drilled yet. On a new cluster, with the [break-glass bundle](#break-glass-bundle):

1. Suspend the replica job of the new store (`kubectl -n <store namespace> patch cronjob <release>-replica -p '{"spec":{"suspend":true}}'`) until the restore is done. It would refuse a store that is still nearly empty, and fail.
2. Set the bundle's remotes, `replica` and `crypt`, in a shell, and a remote for the new store, for example over a port-forward to its Service with its root keys:

   ```sh
   export RCLONE_CONFIG_STORE_TYPE=s3 RCLONE_CONFIG_STORE_PROVIDER=Other RCLONE_CONFIG_STORE_FORCE_PATH_STYLE=true \
     RCLONE_CONFIG_STORE_ENDPOINT=https://localhost:9000 RCLONE_CONFIG_STORE_REGION=<store region> \
     RCLONE_CONFIG_STORE_ACCESS_KEY_ID=<root access key> RCLONE_CONFIG_STORE_SECRET_ACCESS_KEY=<root secret key>
   ```

3. Copy each bucket back: `rclone copy crypt:<bucket> store:<bucket> --ca-cert <store CA>`. The replica is versioned, so a bucket can also come back as it was at a time before a bad copy or a deletion, up to the cloud's 30 days of noncurrent versions: add `--s3-version-at <RFC 3339 time>`, which applies to the `replica` remote under `crypt`.
4. Restore Vault, then each Postgres cluster, as in [Restoring](#restoring). If this cluster is the hub of [remote clusters](09-topologies/50-remote-clusters.md#when-something-is-away), their agents come back once Vault is there, but the certificates you had blocked are accepted again: that page says what to run.
5. Resume the job once its Secret, `<release>-replica-crypt`, holds the bundle's passwords and `prefix` again, which restoring Vault brings back. With the ones a new cluster generates, it would write a second copy that the bundle does not open. A Vault snapshot older than a [rotation](#new-passwords) brings back the replaced passwords and their prefix: compare with the bundle, and write its values to the Vault path (`…/<store app>/replica-crypt`) if they differ.

## Not there yet

- Stores other than an in-cluster RustFS: a cloud S3 as a store.
- Claims of apps on an instance that reads another instance's Vault (`vault.hub`): the render refuses them.
- An alert on a stale etcd snapshot: k3s reports them as `ETCDSnapshotFile` objects, which kube-state-metrics would have to expose.
- Backups of apps' data other than Postgres, Longhorn volumes and etcd.
