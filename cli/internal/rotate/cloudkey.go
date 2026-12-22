package rotate

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"strconv"
	"strings"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/wait"

	"github.com/this-is-tobi/ohmlab/cli/internal/breakglass"
	"github.com/this-is-tobi/ohmlab/cli/internal/vault"
)

const (
	// refreshKey makes the Vault Secrets Operator read Vault at once: it does
	// so whenever an annotation of a VaultStaticSecret changes.
	refreshKey = "ohmlab.fr/refresh"
	// unprovenKey and replacedKey mark, on the VaultStaticSecret, the version of
	// the Vault path that holds a new key: one no copy has worked with yet, then
	// one a copy worked with. The first is set before Vault is written, so that
	// a stop in between cannot make a new key look like the old one.
	unprovenKey = "ohmlab.fr/unproven-key"
	replacedKey = "ohmlab.fr/replaced-key"
	// markLasts is how long a mark is believed: an older key may be what leaked.
	markLasts = 24 * time.Hour
)

// The keys of a replica's ConfigMap that name its two Secrets.
const (
	targetSecret = "targetSecret"
	cryptSecret  = "cryptSecret"
)

// pollJobs is the pause between two looks at a Job.
var pollJobs = 5 * time.Second

// errTooLong is a Job stopped by its own deadline, errJobFailed any other that
// did not work.
var (
	errTooLong   = errors.New("it did not finish in the time the job gives it")
	errJobFailed = errors.New("the job failed")
)

var staticSecrets = schema.GroupVersionResource{Group: "secrets.hashicorp.com", Version: "v1beta1", Resource: "vaultstaticsecrets"}

// cloudReplica is a store's replica, and where one of its Secrets comes from.
type cloudReplica struct {
	namespace, name                 string // of its ConfigMap and of its CronJob
	store, provider, bucket, prefix string
	secret                          string
	source                          *unstructured.Unstructured // the VaultStaticSecret
	mount, path                     string
}

func (r cloudReplica) String() string {
	return fmt.Sprintf("the replica of %s (bucket %s at %s)", r.store, r.bucket, r.provider)
}

// CloudKey replaces the key each store's cloud replica is written with.
func CloudKey() Item {
	return Item{
		Name:    "cloud-key",
		Summary: "a new key for each store's cloud replica",
		Describe: func(ctx context.Context, env Env) ([]string, error) {
			replicas, err := cloudReplicas(ctx, env, targetSecret)
			if err != nil {
				return nil, err
			}
			if len(replicas) == 0 {
				return []string{"nothing: no cloud replica on this cluster"}, nil
			}
			var steps []string
			for _, r := range replicas {
				steps = append(steps,
					fmt.Sprintf("%s: you delete the leaked key at the provider, make a new one, and type it here", r),
					fmt.Sprintf("write it to Vault at %s/%s, and run a copy with it", r.mount, r.path))
			}
			return steps, nil
		},
		Run: rotateCloudKeys,
	}
}

// cloudReplicas lists the replicas, each with the Secret its ConfigMap names
// under secretKey.
func cloudReplicas(ctx context.Context, env Env, secretKey string) ([]cloudReplica, error) {
	cms, err := env.Kube.CoreV1().ConfigMaps("").List(ctx, metav1.ListOptions{LabelSelector: breakglass.ReplicaLabel + "=true"})
	if err != nil {
		return nil, fmt.Errorf("list the replicas' ConfigMaps: %w", err)
	}
	var out []cloudReplica
	for _, cm := range cms.Items {
		r := cloudReplica{namespace: cm.Namespace, name: cm.Name, secret: cm.Data[secretKey],
			store: cm.Data["store"], provider: cm.Data["provider"], bucket: cm.Data["bucket"], prefix: cm.Data["prefix"]}
		all, err := env.Dynamic.Resource(staticSecrets).Namespace(r.namespace).List(ctx, metav1.ListOptions{})
		if err != nil {
			return nil, fmt.Errorf("list the VaultStaticSecrets of %s: %w", r.namespace, err)
		}
		for i := range all.Items {
			if name, _, _ := unstructured.NestedString(all.Items[i].Object, "spec", "destination", "name"); name == r.secret {
				r.source = &all.Items[i]
				r.mount, _, _ = unstructured.NestedString(r.source.Object, "spec", "mount")
				r.path, _, _ = unstructured.NestedString(r.source.Object, "spec", "path")
			}
		}
		if r.secret == "" || r.mount == "" || r.path == "" {
			return nil, fmt.Errorf("%s: no VaultStaticSecret of namespace %s writes its Secret %q: only one that comes from Vault is supported", r, r.namespace, r.secret)
		}
		out = append(out, r)
	}
	return out, nil
}

func rotateCloudKeys(ctx context.Context, env Env) error {
	replicas, err := cloudReplicas(ctx, env, targetSecret)
	if err != nil {
		return err
	}
	if len(replicas) == 0 {
		env.UI.Info("Nothing to do: no cloud replica on this cluster.")
		return nil
	}
	_, c, stop, err := vaultAsRoot(ctx, env)
	if err != nil {
		return err
	}
	defer stop()
	for _, r := range replicas {
		if err := rotateCloudKey(ctx, env, c, r); err != nil {
			return fmt.Errorf("%s: %w", r, err)
		}
	}
	return nil
}

func rotateCloudKey(ctx context.Context, env Env, c *vault.Client, r cloudReplica) error {
	cron, err := env.Kube.BatchV1().CronJobs(r.namespace).Get(ctx, r.name, metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("read the CronJob that copies to it: %w", err)
	}
	stored, err := c.KVRead(ctx, r.mount, r.path)
	if err != nil {
		return err
	}
	if at, ok := r.marked(replacedKey, stored.Version, env.Now()); ok {
		again, err := env.UI.Ask(fmt.Sprintf("The key of %s was already replaced at %s, and a copy worked with it. Replace it again?", r, at))
		if err != nil || !again {
			return err
		}
	}
	at, isNew := r.marked(unprovenKey, stored.Version, env.Now())
	retry := false
	if isNew {
		if retry, err = env.UI.Ask(fmt.Sprintf("A new key was stored for %s at %s, and no copy has worked with it yet. Try it again, rather than type another?", r, at)); err != nil {
			return err
		}
	}
	data, version := stored.Data, stored.Version
	if !retry {
		if data, err = askCloudKey(env, r, stored.Data); err != nil {
			return err
		}
		switch {
		case !sameKey(data, stored.Data):
			version++
			if err := env.UI.Step("Store the new key in Vault").Done(storeKey(ctx, env, c, r, data, stored.Version)); err != nil {
				return err
			}
		case !isNew:
			return errors.New("this is the key in use, not a new one")
		}
	}

	step := env.UI.Step("Wait for the cluster to read it")
	if step.Done(adopt(ctx, env, r, map[string]string{"ACCESS_KEY": text(data, "accessKey"), "SECRET_KEY": text(data, "secretKey")})) != nil {
		return notAdopted(r, "cloud-key")
	}

	step = env.UI.Step("Run a copy with it, which can take a while")
	if err := step.Done(runJob(ctx, env, cron, "rotate")); err != nil {
		return fmt.Errorf("the new key is stored, but no copy has worked with it: run ohmlab rotate cloud-key again, to try it once more or to type another: %w", err)
	}
	return annotate(ctx, env, r, map[string]any{unprovenKey: nil, replacedKey: mark(version, env.Now())})
}

func mark(version int64, now time.Time) string {
	return fmt.Sprintf("%d %s", version, now.UTC().Format(time.RFC3339))
}

// marked reports whether the replica bears that mark for this version of the
// Vault path, and when it got it.
func (r cloudReplica) marked(key string, version int64, now time.Time) (string, bool) {
	marked, since, _ := strings.Cut(r.source.GetAnnotations()[key], " ")
	at, err := time.Parse(time.RFC3339, since)
	if err != nil || marked != strconv.FormatInt(version, 10) || now.Sub(at) > markLasts {
		return "", false
	}
	return at.Local().Format("15:04 on 2 January"), true
}

func sameKey(a, b map[string]any) bool {
	return a["accessKey"] == b["accessKey"] && a["secretKey"] == b["secretKey"]
}

// storeKey marks the version it is about to write, then writes it.
func storeKey(ctx context.Context, env Env, c *vault.Client, r cloudReplica, data map[string]any, version int64) error {
	if err := annotate(ctx, env, r, map[string]any{unprovenKey: mark(version+1, env.Now())}); err != nil {
		return err
	}
	return store(ctx, c, r, data, version)
}

// store replaces that version of the Vault path with data.
func store(ctx context.Context, c *vault.Client, r cloudReplica, data map[string]any, version int64) error {
	_, err := c.KVWriteCAS(ctx, r.mount, r.path, data, version)
	if err == nil {
		return nil
	}
	// The write may have landed though its answer did not.
	if now, readErr := c.KVRead(ctx, r.mount, r.path); readErr == nil && now.Version == version+1 && reflect.DeepEqual(now.Data, data) {
		return nil
	}
	return err
}

// text is a key of a Vault path, empty when it is missing or no string.
func text(data map[string]any, key string) string {
	s, _ := data[key].(string)
	return s
}

// askCloudKey has the operator replace the key at the provider, and returns
// what the Vault path must hold.
func askCloudKey(env Env, r cloudReplica, current map[string]any) (map[string]any, error) {
	env.UI.Info("%s: delete the leaked key at the provider first, then make a new one for the same application.", r)
	ok, err := env.UI.Ask("Is the old key deleted, and the new one at hand?")
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("stopped, nothing was changed here")
	}
	access, err := env.UI.Secret("New access key")
	if err != nil {
		return nil, err
	}
	secret, err := env.UI.Secret("New secret key")
	if err != nil {
		return nil, err
	}
	switch {
	case access == "" || secret == "":
		return nil, errors.New("a key has two values, none of them empty")
	case access == secret:
		return nil, errors.New("the access key and the secret key are the same value")
	}
	data := maps.Clone(current)
	if data == nil {
		data = map[string]any{}
	}
	data["accessKey"], data["secretKey"] = access, secret
	return data, nil
}

func annotate(ctx context.Context, env Env, r cloudReplica, annotations map[string]any) error {
	patch, err := json.Marshal(map[string]any{"metadata": map[string]any{"annotations": annotations}})
	if err != nil {
		return err
	}
	_, err = env.Dynamic.Resource(staticSecrets).Namespace(r.namespace).Patch(ctx, r.source.GetName(), types.MergePatchType, patch, metav1.PatchOptions{})
	return err
}

// adopt has the Vault Secrets Operator read Vault now, and waits for the
// Secret to hold what it should.
func adopt(ctx context.Context, env Env, r cloudReplica, want map[string]string) error {
	if err := annotate(ctx, env, r, map[string]any{refreshKey: strconv.FormatInt(env.Now().Unix(), 10)}); err != nil {
		return err
	}
	return wait.PollUntilContextTimeout(ctx, 2*time.Second, 2*time.Minute, true, func(ctx context.Context) (bool, error) {
		s, err := env.Kube.CoreV1().Secrets(r.namespace).Get(ctx, r.secret, metav1.GetOptions{})
		if err != nil {
			return false, nil // the operator may be writing it
		}
		for k, v := range want {
			if string(s.Data[k]) != v {
				return false, nil
			}
		}
		return true, nil
	})
}

func notAdopted(r cloudReplica, item string) error {
	return fmt.Errorf("Vault holds the new values, but Secret %s/%s does not: see kubectl describe vaultstaticsecret -n %s %s, then run ohmlab rotate %s again",
		r.namespace, r.secret, r.namespace, r.source.GetName(), item)
}

// runJob runs the CronJob's job once, as kubectl create job --from does, with
// more settings if any. A failed one is kept a day for its logs.
func runJob(ctx context.Context, env Env, cron *batchv1.CronJob, purpose string, settings ...corev1.EnvVar) error {
	jobs := env.Kube.BatchV1().Jobs(cron.Namespace)
	controller, day := true, int32((24 * time.Hour).Seconds())
	annotations := map[string]string{"cronjob.kubernetes.io/instantiate": "manual"}
	maps.Copy(annotations, cron.Spec.JobTemplate.Annotations)
	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Namespace:   cron.Namespace,
			Name:        fmt.Sprintf("%s-%s-%d", cron.Name, purpose, env.Now().Unix()),
			Labels:      cron.Spec.JobTemplate.Labels,
			Annotations: annotations,
			OwnerReferences: []metav1.OwnerReference{{
				APIVersion: "batch/v1", Kind: "CronJob", Name: cron.Name, UID: cron.UID, Controller: &controller,
			}},
		},
		Spec: *cron.Spec.JobTemplate.Spec.DeepCopy(),
	}
	job.Spec.TTLSecondsAfterFinished = &day
	for i := range job.Spec.Template.Spec.Containers {
		job.Spec.Template.Spec.Containers[i].Env = append(job.Spec.Template.Spec.Containers[i].Env, settings...)
	}
	if _, err := jobs.Create(ctx, job, metav1.CreateOptions{}); err != nil {
		return err
	}
	logs := fmt.Sprintf("kubectl logs -n %s job/%s", job.Namespace, job.Name)
	err := wait.PollUntilContextTimeout(ctx, pollJobs, longest(cron), true, func(ctx context.Context) (bool, error) {
		j, err := jobs.Get(ctx, job.Name, metav1.GetOptions{})
		if err != nil {
			return false, nil // an answer the API server did not give is no verdict
		}
		done, failed := finished(j)
		switch {
		case failed == batchv1.JobReasonDeadlineExceeded:
			return false, fmt.Errorf("%w: %s", errTooLong, logs)
		case failed != "":
			return false, fmt.Errorf("%w (%s): %s", errJobFailed, failed, logs)
		}
		return done, nil
	})
	if err != nil {
		if wait.Interrupted(err) {
			err = fmt.Errorf("the job is still running: %s", logs)
		}
		return err
	}
	background := metav1.DeletePropagationBackground
	if err := jobs.Delete(ctx, job.Name, metav1.DeleteOptions{PropagationPolicy: &background}); err != nil {
		env.UI.Warn("Job %s/%s worked but could not be deleted, it goes in a day: %v", job.Namespace, job.Name, err)
	}
	return nil
}

// longest is how long a Job of the CronJob can take.
func longest(cron *batchv1.CronJob) time.Duration {
	if d := cron.Spec.JobTemplate.Spec.ActiveDeadlineSeconds; d != nil {
		return time.Duration(*d)*time.Second + 5*time.Minute
	}
	return time.Hour
}

// finished reports whether a Job ended, and the reason when it failed.
func finished(j *batchv1.Job) (done bool, failed string) {
	for _, cond := range j.Status.Conditions {
		if cond.Status != corev1.ConditionTrue {
			continue
		}
		switch cond.Type {
		case batchv1.JobComplete:
			return true, ""
		case batchv1.JobFailed:
			return true, cmp.Or(cond.Reason, "no reason given")
		}
	}
	return false, ""
}
