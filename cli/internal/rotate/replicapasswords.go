package rotate

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/wait"

	"github.com/this-is-tobi/ohmlab/cli/internal/secretgen"
)

const (
	replicaPasswords = "replica-passwords"
	passwordLength   = 48 // as the seed makes them
)

// ReplicaPasswords replaces the passwords each store's cloud replica is
// encrypted with. New ones cannot read what is there, so everything is copied
// again under a prefix of its own, then the old copy goes.
//
// The passwords, their prefix and the ones they replace live in one Vault path
// and change in one write: what the path holds is where the rotation stands.
func ReplicaPasswords() Item {
	return Item{
		Name:     replicaPasswords,
		Summary:  "new passwords for each store's cloud replica, and a full copy under them",
		Describe: describeReplicaPasswords,
		Run:      rotateReplicaPasswords,
	}
}

func describeReplicaPasswords(ctx context.Context, env Env) ([]string, error) {
	replicas, err := cloudReplicas(ctx, env, cryptSecret)
	if err != nil {
		return nil, err
	}
	if len(replicas) == 0 {
		return []string{"nothing: no cloud replica on this cluster"}, nil
	}
	var steps []string
	for _, r := range replicas {
		if _, err := copyJob(ctx, env, r); err != nil {
			return nil, err
		}
		s, err := env.Kube.CoreV1().Secrets(r.namespace).Get(ctx, r.secret, metav1.GetOptions{})
		if err != nil {
			return nil, fmt.Errorf("%s: %w", r, err)
		}
		old := string(s.Data["PREVIOUS_PREFIX"])
		if old != "" {
			steps = append(steps, fmt.Sprintf("%s: finish the copy an earlier run began under %s", r, s.Data["PREFIX"]))
		} else {
			if old = string(s.Data["PREFIX"]); old == "" {
				old = r.prefix
			}
			steps = append(steps,
				fmt.Sprintf("%s: copy once with the passwords in use: the store must still hold what the replica does", r),
				fmt.Sprintf("%s: make new passwords and a new prefix, and write them to Vault at %s/%s", r, r.mount, r.path),
				"copy everything again under them, which can take hours: the hourly job goes on with what one run leaves")
		}
		steps = append(steps, fmt.Sprintf("delete the copy under %s, which the replaced passwords open, once the new one holds as much", old))
	}
	return steps, nil
}

func rotateReplicaPasswords(ctx context.Context, env Env) error {
	replicas, err := cloudReplicas(ctx, env, cryptSecret)
	if err != nil {
		return err
	}
	if len(replicas) == 0 {
		env.UI.Info("Nothing to do: no cloud replica on this cluster.")
		return nil
	}
	for _, r := range replicas {
		if err := rotateReplicaPassword(ctx, env, r); err != nil {
			return fmt.Errorf("%s: %w", r, err)
		}
	}
	return nil
}

func rotateReplicaPassword(ctx context.Context, env Env, r cloudReplica) error {
	cron, err := copyJob(ctx, env, r)
	if err != nil {
		return err
	}
	if err := inUseWorks(ctx, env, r, cron); err != nil {
		return err
	}
	data, err := changePath(ctx, env, r, "Store new passwords and a new prefix in Vault", func(data map[string]any) error {
		if text(data, "previousPrefix") != "" {
			return errNothingToWrite // an earlier run began
		}
		return newPasswords(data, r.prefix, env.Now().UTC().Format("20060102150405"))
	})
	if err != nil {
		return err
	}
	if env.UI.Step("Wait for the cluster to read them").Done(adopt(ctx, env, r, cryptKeys(data))) != nil {
		return notAdopted(r, replicaPasswords)
	}

	err = env.UI.Step("Copy everything under them, which can take a while").Done(runJob(ctx, env, cron, "rotate"))
	switch {
	case errors.Is(err, errTooLong):
		return fmt.Errorf("the copy needs more than one run: the hourly job goes on with it. "+
			"Once kubectl get jobs -n %s shows one complete, run ohmlab rotate %s again to delete the old copy: %w", r.namespace, replicaPasswords, err)
	case err != nil:
		return fmt.Errorf("the copy under the new passwords is not complete, so the old one stays: run ohmlab rotate %s again: %w", replicaPasswords, err)
	}

	step := env.UI.Step("Delete the copy the replaced passwords open")
	err = othersEnded(ctx, env, cron)
	if err == nil {
		err = runJob(ctx, env, cron, "purge", corev1.EnvVar{Name: "PURGE_PREVIOUS", Value: "true"})
	}
	switch err := step.Done(err); {
	case errors.Is(err, errJobFailed):
		return fmt.Errorf("the job did not delete the old copy, and its log says why. If the new one holds less, the store may have lost data: "+
			"look at it before you set replica.allowShrink. Then run ohmlab rotate %s again: %w", replicaPasswords, err)
	case err != nil:
		return fmt.Errorf("the new copy is complete, but the old one is still there: run ohmlab rotate %s again: %w", replicaPasswords, err)
	}

	data, err = changePath(ctx, env, r, "Forget the replaced passwords", func(data map[string]any) error {
		data["previousPrefix"], data["previousPassword"], data["previousPassword2"] = "", "", ""
		return nil
	})
	if err != nil {
		return err
	}
	if err := adopt(ctx, env, r, cryptKeys(data)); err != nil {
		env.UI.Warn("Secret %s/%s still holds the replaced passwords, which open nothing any more: it follows Vault within the hour", r.namespace, r.secret)
	}
	return nil
}

// inUseWorks makes sure, before new passwords, that a copy with the ones in use
// works. The job knows a store that lost data by comparing it with the replica,
// and under a new prefix there is nothing to compare with.
func inUseWorks(ctx context.Context, env Env, r cloudReplica, cron *batchv1.CronJob) error {
	_, c, stop, err := vaultAsRoot(ctx, env)
	if err != nil {
		return err
	}
	stored, err := c.KVRead(ctx, r.mount, r.path)
	stop()
	if err != nil {
		return err
	}
	if text(stored.Data, "previousPrefix") != "" {
		return nil // an earlier run began
	}
	err = env.UI.Step("Copy once with the passwords in use").Done(runJob(ctx, env, cron, "verify"))
	switch {
	case errors.Is(err, errTooLong):
		return fmt.Errorf("the replica is behind, and nothing was changed: let the hourly job catch up. "+
			"Once kubectl get jobs -n %s shows one complete, run ohmlab rotate %s again: %w", r.namespace, replicaPasswords, err)
	case errors.Is(err, errJobFailed):
		return fmt.Errorf("the copy does not work with the passwords in use, and nothing was changed: "+
			"the store may have lost data, which the replica then still holds. The log says more: %w", err)
	case err != nil:
		return fmt.Errorf("nothing was changed: %w", err)
	}
	return nil
}

// copyJob returns the CronJob that copies to the replica, once sure that it
// would: a copy that proves nothing must not let the old one go.
func copyJob(ctx context.Context, env Env, r cloudReplica) (*batchv1.CronJob, error) {
	cron, err := env.Kube.BatchV1().CronJobs(r.namespace).Get(ctx, r.name, metav1.GetOptions{})
	if err != nil {
		return nil, fmt.Errorf("%s: read the CronJob that copies to it: %w", r, err)
	}
	settings := map[string]string{}
	for _, c := range cron.Spec.JobTemplate.Spec.Template.Spec.Containers {
		for _, e := range c.Env {
			settings[e.Name] = e.Value
		}
	}
	at := fmt.Sprintf("CronJob %s/%s", cron.Namespace, cron.Name)
	for _, name := range []string{"CRYPT_PREFIX", "PREVIOUS_PREFIX"} {
		if _, ok := settings[name]; !ok {
			return nil, fmt.Errorf("%s: %s does not take its prefix from the passwords' Secret: update the catalog the cluster runs", r, at)
		}
	}
	if cron.Spec.Suspend != nil && *cron.Spec.Suspend {
		return nil, fmt.Errorf("%s: %s is suspended, as during a restore: the store may not hold everything the replica does", r, at)
	}
	if settings["DRY_RUN"] == "true" {
		return nil, fmt.Errorf("%s: %s is a dry run, which copies nothing: turn replica.dryRun off first", r, at)
	}
	return cron, nil
}

var errNothingToWrite = errors.New("nothing to write")

// changePath makes one change to the replica's Vault path, and returns what it
// holds then. The connection does not outlive it: a copy takes long enough to
// lose one.
func changePath(ctx context.Context, env Env, r cloudReplica, title string, change func(map[string]any) error) (map[string]any, error) {
	_, c, stop, err := vaultAsRoot(ctx, env)
	if err != nil {
		return nil, err
	}
	defer stop()
	stored, err := c.KVRead(ctx, r.mount, r.path)
	if err != nil {
		return nil, err
	}
	data := maps.Clone(stored.Data)
	if data == nil {
		data = map[string]any{}
	}
	switch err := change(data); {
	case errors.Is(err, errNothingToWrite):
		return stored.Data, nil
	case err != nil:
		return nil, err
	}
	return data, env.UI.Step(title).Done(store(ctx, c, r, data, stored.Version))
}

// newPasswords sets new passwords and their prefix, and keeps the ones they
// replace beside them. first is the prefix of the passwords the store began
// with, which name none.
func newPasswords(data map[string]any, first, stamp string) error {
	old := map[string]string{"previousPrefix": text(data, "prefix"), "previousPassword": text(data, "password"), "previousPassword2": text(data, "password2")}
	if old["previousPrefix"] == "" {
		old["previousPrefix"] = first
	}
	for k, v := range old {
		if v == "" {
			return fmt.Errorf("the Vault path has no %s to replace", strings.ToLower(strings.TrimPrefix(k, "previous")))
		}
		data[k] = v
	}
	for _, k := range []string{"password", "password2"} {
		v, err := secretgen.Random(passwordLength)
		if err != nil {
			return err
		}
		data[k] = v
	}
	data["prefix"] = first + "-" + stamp
	return nil
}

// cryptKeys is what the job's Secret holds once it follows data.
func cryptKeys(data map[string]any) map[string]string {
	return map[string]string{"PASSWORD": text(data, "password"), "PASSWORD2": text(data, "password2"), "PREFIX": text(data, "prefix"),
		"PREVIOUS_PREFIX": text(data, "previousPrefix"), "PREVIOUS_PASSWORD": text(data, "previousPassword"), "PREVIOUS_PASSWORD2": text(data, "previousPassword2")}
}

// othersEnded waits until no Job of the CronJob runs: one that began with the
// replaced passwords would write to the old copy while it is deleted.
func othersEnded(ctx context.Context, env Env, cron *batchv1.CronJob) error {
	err := wait.PollUntilContextTimeout(ctx, pollJobs, longest(cron), true, func(ctx context.Context) (bool, error) {
		jobs, err := env.Kube.BatchV1().Jobs(cron.Namespace).List(ctx, metav1.ListOptions{})
		if err != nil {
			return false, nil // an answer the API server did not give is no verdict
		}
		return !slices.ContainsFunc(jobs.Items, func(j batchv1.Job) bool {
			done, _ := finished(&j)
			return metav1.IsControlledBy(&j, cron) && !done
		}), nil
	})
	if wait.Interrupted(err) {
		return fmt.Errorf("another copy is still running: kubectl get jobs -n %s", cron.Namespace)
	}
	return err
}
