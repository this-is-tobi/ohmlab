package rotate

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	k8stesting "k8s.io/client-go/testing"
)

const cryptPath = "secrets/stores/backups/replica-crypt"

// far is a store's replica: what each prefix of the cloud bucket holds, by the
// password that opens it, as the job's script would leave it.
type far struct {
	*cluster
	cloud map[string]string
	// fails says which Jobs do not work, counted from 1, and the reason they
	// end with.
	fails map[int]string
	// writes counts what was written to Vault before each Job.
	writes []int
}

// withPasswords gives the cluster a store whose replica job takes its
// passwords and its prefix from Vault, with one complete copy.
func withPasswords(t *testing.T) *far {
	t.Helper()
	f := &far{cluster: newCluster(t), cloud: map[string]string{"home": "P1-leaked"}, fails: map[int]string{}}
	f.SetKV(cryptPath, map[string]any{"password": "P1-leaked", "password2": "P2-leaked", "prefix": "",
		"previousPrefix": "", "previousPassword": "", "previousPassword2": "", "note": "kept"})
	optional := func(names ...string) (env []corev1.EnvVar) {
		for _, n := range names {
			env = append(env, corev1.EnvVar{Name: n})
		}
		return env
	}
	meta := metav1.ObjectMeta{Namespace: storeNS, Name: replica, UID: "cron-uid"}
	for _, o := range []runtime.Object{
		&corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{Namespace: storeNS, Name: replica, Labels: map[string]string{"ohmlab.fr/replica": "true"}},
			Data:       map[string]string{"store": "backups", "provider": "Somewhere", "bucket": "far-away", "prefix": "home", "cryptSecret": replica + "-crypt"},
		},
		&corev1.Secret{ObjectMeta: metav1.ObjectMeta{Namespace: storeNS, Name: replica + "-crypt"},
			Data: map[string][]byte{"PASSWORD": []byte("P1-leaked"), "PASSWORD2": []byte("P2-leaked")}},
		&batchv1.CronJob{ObjectMeta: meta, Spec: batchv1.CronJobSpec{JobTemplate: batchv1.JobTemplateSpec{
			Spec: batchv1.JobSpec{Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{
				Name: "rclone", Env: append(optional("CRYPT_PREFIX", "PREVIOUS_PREFIX"), corev1.EnvVar{Name: "DRY_RUN", Value: "false"}),
			}}}}},
		}}},
	} {
		if err := f.kube.Tracker().Add(o); err != nil {
			t.Fatal(err)
		}
	}
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
		map[schema.GroupVersionResource]string{staticSecrets: "VaultStaticSecretList"},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "secrets.hashicorp.com/v1beta1", "kind": "VaultStaticSecret",
			"metadata": map[string]any{"namespace": storeNS, "name": replica + "-crypt"},
			"spec": map[string]any{"mount": "secrets", "path": strings.TrimPrefix(cryptPath, "secrets/"),
				"destination": map[string]any{"name": replica + "-crypt"}},
		}})
	dyn.PrependReactor("patch", "vaultstaticsecrets", func(k8stesting.Action) (bool, runtime.Object, error) {
		s := f.crypt(t)
		s.Data = map[string][]byte{}
		for from, to := range map[string]string{"password": "PASSWORD", "password2": "PASSWORD2", "prefix": "PREFIX",
			"previousPrefix": "PREVIOUS_PREFIX", "previousPassword": "PREVIOUS_PASSWORD", "previousPassword2": "PREVIOUS_PASSWORD2"} {
			v, _ := f.KV(cryptPath)[from].(string)
			s.Data[to] = []byte(v)
		}
		return false, nil, f.kube.Tracker().Update(corev1.SchemeGroupVersion.WithResource("secrets"), s, storeNS)
	})
	f.env.Dynamic = dyn
	f.kube.PrependReactor("create", "jobs", func(a k8stesting.Action) (bool, runtime.Object, error) {
		j := a.(k8stesting.CreateAction).GetObject().(*batchv1.Job)
		f.writes = append(f.writes, f.kvWrites())
		j.Status.Conditions = []batchv1.JobCondition{f.work(t, j)}
		f.jobs = append(f.jobs, j)
		return true, j, f.kube.Tracker().Create(a.GetResource(), j, a.GetNamespace())
	})
	f.yes()
	return f
}

// work does what the job's script does with this Secret.
func (f *far) work(t *testing.T, j *batchv1.Job) batchv1.JobCondition {
	failed := func(reason string) batchv1.JobCondition {
		return batchv1.JobCondition{Type: batchv1.JobFailed, Status: corev1.ConditionTrue, Reason: reason}
	}
	if reason := f.fails[len(f.jobs)+1]; reason != "" {
		return failed(reason)
	}
	s := map[string]string{}
	for k, v := range f.crypt(t).Data {
		s[k] = string(v)
	}
	if s["PREFIX"] == "" {
		s["PREFIX"] = "home"
	}
	if purges(j) {
		if f.cloud[s["PREFIX"]] != s["PASSWORD"] || s["PREVIOUS_PREFIX"] == "" || s["PREVIOUS_PREFIX"] == s["PREFIX"] {
			return failed("BackoffLimitExceeded")
		}
		delete(f.cloud, s["PREVIOUS_PREFIX"])
	} else {
		f.cloud[s["PREFIX"]] = s["PASSWORD"]
	}
	return batchv1.JobCondition{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}
}

func purges(j *batchv1.Job) bool {
	return slices.Contains(j.Spec.Template.Spec.Containers[0].Env, corev1.EnvVar{Name: "PURGE_PREVIOUS", Value: "true"})
}

func (f *far) kvWrites() int {
	n := 0
	for _, call := range f.Calls() {
		if call == "POST secrets/data/"+strings.TrimPrefix(cryptPath, "secrets/") {
			n++
		}
	}
	return n
}

func (f *far) crypt(t *testing.T) *corev1.Secret {
	t.Helper()
	o, err := f.kube.Tracker().Get(corev1.SchemeGroupVersion.WithResource("secrets"), storeNS, replica+"-crypt")
	if err != nil {
		t.Fatal(err)
	}
	return o.(*corev1.Secret).DeepCopy()
}

func (f *far) cron(t *testing.T, change func(*batchv1.CronJob)) {
	t.Helper()
	jobs := f.kube.BatchV1().CronJobs(storeNS)
	cj, err := jobs.Get(context.Background(), replica, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	change(cj)
	if _, err := jobs.Update(context.Background(), cj, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
}

func TestReplicaPasswordsCopiesThenDeletesTheOldCopy(t *testing.T) {
	f := withPasswords(t)
	if err := ReplicaPasswords().Run(t.Context(), f.env); err != nil {
		t.Fatal(err)
	}
	if len(f.jobs) != 3 || purges(f.jobs[0]) || purges(f.jobs[1]) || !purges(f.jobs[2]) {
		t.Fatalf("want a copy as before, a new copy, then a purge: %d jobs", len(f.jobs))
	}
	kv := f.KV(cryptPath)
	for _, k := range []string{"password", "password2"} {
		if v := kv[k].(string); len(v) != 48 || strings.Contains(v, "leaked") {
			t.Errorf("%s is not a new password of 48 characters", k)
		}
	}
	if kv["password"] == kv["password2"] {
		t.Error("the two passwords are the same")
	}
	if want := "home-20261222120000"; kv["prefix"] != want {
		t.Errorf("prefix = %v, want %s", kv["prefix"], want)
	}
	for _, k := range []string{"previousPrefix", "previousPassword", "previousPassword2"} {
		if kv[k] != "" {
			t.Errorf("%s is still there", k)
		}
	}
	if kv["note"] != "kept" {
		t.Error("a key of the path nobody asked to change is gone")
	}
	if want := map[string]string{"home-20261222120000": kv["password"].(string)}; !maps.Equal(f.cloud, want) {
		t.Errorf("the cloud holds the prefixes %v, want the new one alone", slices.Collect(maps.Keys(f.cloud)))
	}
	if len(f.crypt(t).Data["PREVIOUS_PASSWORD"]) != 0 {
		t.Error("the Secret still holds the leaked password")
	}
}

// Passwords without their prefix, or the reverse, would have the hourly job
// delete a copy it cannot read.
func TestThePasswordsAndThePrefixChangeInOneWrite(t *testing.T) {
	f := withPasswords(t)
	if err := ReplicaPasswords().Run(t.Context(), f.env); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.writes, []int{0, 1, 1}) || f.kvWrites() != 2 {
		t.Errorf("writes before each job %v, %d in all: want one before the new copy, and one after the purge", f.writes, f.kvWrites())
	}
}

func TestReplicaPasswordsCanBeReplacedAgain(t *testing.T) {
	f := withPasswords(t)
	if err := ReplicaPasswords().Run(t.Context(), f.env); err != nil {
		t.Fatal(err)
	}
	f.env.Now = func() time.Time { return noon.Add(time.Hour) }
	if err := ReplicaPasswords().Run(t.Context(), f.env); err != nil {
		t.Fatal(err)
	}
	if want := "home-20261222130000"; f.KV(cryptPath)["prefix"] != want || len(f.cloud) != 1 {
		t.Errorf("prefix %v, %d copies: want %s alone", f.KV(cryptPath)["prefix"], len(f.cloud), want)
	}
}

// A first copy can take longer than one run of the job: the hourly runs go on
// with it, and nothing is deleted before one of them is through.
func TestACopyTooLongIsResumed(t *testing.T) {
	f := withPasswords(t)
	f.fails[2] = "DeadlineExceeded"
	err := ReplicaPasswords().Run(t.Context(), f.env)
	if err == nil || !strings.Contains(err.Error(), "goes on") {
		t.Fatalf("want an error saying the hourly job goes on: %v", err)
	}
	kv := f.KV(cryptPath)
	if len(f.jobs) != 2 || f.cloud["home"] != "P1-leaked" || kv["previousPrefix"] != "home" ||
		kv["previousPassword"] != "P1-leaked" || kv["previousPassword2"] != "P2-leaked" {
		t.Fatal("the only complete copy must stay, with what opens it")
	}
	f.env.Now = func() time.Time { return noon.Add(5 * time.Hour) }
	if err := ReplicaPasswords().Run(t.Context(), f.env); err != nil {
		t.Fatal(err)
	}
	after := f.KV(cryptPath)
	if after["password"] != kv["password"] || after["prefix"] != kv["prefix"] {
		t.Error("the second run began another rotation")
	}
	if _, old := f.cloud["home"]; old || len(f.cloud) != 1 {
		t.Errorf("the old copy is still there: %d copies", len(f.cloud))
	}
	if len(f.jobs) != 4 {
		t.Errorf("%d jobs, want the second run to do the copy and the purge alone", len(f.jobs))
	}
}

// A store that lost its data fails the hourly job. Under a new prefix nothing
// is there to compare with, so that alarm would end, and the old copy, the only
// good one, be next.
func TestPasswordsStayWhileTheJobFails(t *testing.T) {
	for reason, want := range map[string]string{"BackoffLimitExceeded": "lost data", "DeadlineExceeded": "catch up"} {
		f := withPasswords(t)
		f.fails[1] = reason
		err := ReplicaPasswords().Run(t.Context(), f.env)
		if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "nothing was changed") {
			t.Errorf("%s: error %v, want one saying %q and that nothing was changed", reason, err, want)
		}
		if len(f.jobs) != 1 || f.kvWrites() != 0 {
			t.Errorf("%s: %d jobs, %d writes to Vault", reason, len(f.jobs), f.kvWrites())
		}
	}

	f := withPasswords(t)
	f.kube.PrependReactor("create", "jobs", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("the API server is away")
	})
	err := ReplicaPasswords().Run(t.Context(), f.env)
	if err == nil || !strings.Contains(err.Error(), "nothing was changed") || strings.Contains(err.Error(), "lost data") {
		t.Errorf("no job: error %v, want one that does not suspect the store", err)
	}
}

func TestAFailureNeverLosesWhatOpensTheOldCopy(t *testing.T) {
	for _, tt := range []struct {
		name string
		nth  int // the Job that fails
		want string
	}{{"the copy", 2, "the old one stays"}, {"the purge", 3, "lost data"}} {
		t.Run(tt.name, func(t *testing.T) {
			f := withPasswords(t)
			f.fails[tt.nth] = "BackoffLimitExceeded"
			err := ReplicaPasswords().Run(t.Context(), f.env)
			if err == nil || !strings.Contains(err.Error(), "kubectl logs -n "+storeNS+" job/") || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("want an error naming the logs, and saying %q: %v", tt.want, err)
			}
			if f.cloud["home"] != "P1-leaked" || f.KV(cryptPath)["previousPassword"] != "P1-leaked" {
				t.Error("the old copy, or what opens it, is gone")
			}
			f.env.Now = func() time.Time { return noon.Add(time.Minute) }
			if err := ReplicaPasswords().Run(t.Context(), f.env); err != nil {
				t.Errorf("running again: %v", err)
			}
			if _, old := f.cloud["home"]; old {
				t.Error("running again did not finish")
			}
		})
	}
}

func TestAJobThatCannotCopyIsRefusedFirst(t *testing.T) {
	yes := true
	for _, tt := range []struct {
		name, want string
		change     func(*batchv1.CronJob)
	}{
		{"suspended", "suspended", func(c *batchv1.CronJob) { c.Spec.Suspend = &yes }},
		{"a dry run", "dry run", func(c *batchv1.CronJob) {
			c.Spec.JobTemplate.Spec.Template.Spec.Containers[0].Env[2].Value = "true"
		}},
		{"an older catalog", "catalog", func(c *batchv1.CronJob) {
			env := &c.Spec.JobTemplate.Spec.Template.Spec.Containers[0].Env
			*env = (*env)[1:]
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := withPasswords(t)
			f.cron(t, tt.change)
			for step, err := range map[string]error{
				"Describe": func() error { _, err := ReplicaPasswords().Describe(t.Context(), f.env); return err }(),
				"Run":      ReplicaPasswords().Run(t.Context(), f.env),
			} {
				if err == nil || !strings.Contains(err.Error(), tt.want) {
					t.Errorf("%s: want an error saying %q, got %v", step, tt.want, err)
				}
			}
			if len(f.jobs) != 0 || f.kvWrites() != 0 {
				t.Error("something was changed")
			}
		})
	}
}

// A copy that began before the change writes under the old prefix until it
// ends: deleted too early, the old copy would come back.
func TestAnOlderRunningCopyIsWaitedFor(t *testing.T) {
	defer func(d time.Duration) { pollJobs = d }(pollJobs)
	pollJobs = time.Millisecond
	f := withPasswords(t)
	controller := true
	old := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Namespace: storeNS, Name: replica + "-29000000",
		OwnerReferences: []metav1.OwnerReference{{Kind: "CronJob", Name: replica, UID: "cron-uid", Controller: &controller}}}}
	if err := f.kube.Tracker().Add(old); err != nil {
		t.Fatal(err)
	}
	looked := 0
	f.kube.PrependReactor("list", "jobs", func(k8stesting.Action) (bool, runtime.Object, error) {
		if len(f.jobs) != 2 {
			t.Errorf("%d jobs began while an older one runs, want the copies alone", len(f.jobs))
		}
		if looked++; looked == 3 {
			done := old.DeepCopy()
			done.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
			return false, nil, f.kube.Tracker().Update(batchv1.SchemeGroupVersion.WithResource("jobs"), done, storeNS)
		}
		return false, nil, nil
	})
	if err := ReplicaPasswords().Run(t.Context(), f.env); err != nil {
		t.Fatal(err)
	}
	if looked != 3 || len(f.jobs) != 3 {
		t.Errorf("looked %d times, %d jobs", looked, len(f.jobs))
	}
}

func TestReplicaPasswordsPrintsNoValue(t *testing.T) {
	f := withPasswords(t)
	f.fails[2] = "BackoffLimitExceeded"
	err := ReplicaPasswords().Run(t.Context(), f.env)
	_, describeErr := ReplicaPasswords().Describe(t.Context(), f.env)
	kv := f.KV(cryptPath)
	if err == nil || describeErr != nil {
		t.Fatal(err, describeErr)
	}
	f.env.Now = func() time.Time { return noon.Add(time.Minute) }
	if err := ReplicaPasswords().Run(t.Context(), f.env); err != nil {
		t.Fatal(err)
	}
	said := f.out.String() + err.Error()
	for _, v := range []string{"P1-leaked", "P2-leaked", kv["password"].(string), kv["password2"].(string)} {
		if strings.Contains(said, v) {
			t.Error("a password was printed")
		}
	}
}

func TestReplicaPasswordsDescribesWithoutChanging(t *testing.T) {
	f := withPasswords(t)
	steps, err := ReplicaPasswords().Describe(t.Context(), f.env)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"with the passwords in use", "secrets/stores/backups/replica-crypt", "delete the copy under home,", "backups"} {
		if !strings.Contains(strings.Join(steps, "\n"), want) {
			t.Errorf("the plan does not say %q: %q", want, steps)
		}
	}
	if len(f.jobs) != 0 || f.kvWrites() != 0 {
		t.Error("describing changed something")
	}

	f.fails[2] = "DeadlineExceeded"
	_ = ReplicaPasswords().Run(t.Context(), f.env)
	steps, err = ReplicaPasswords().Describe(t.Context(), f.env)
	if err != nil || !strings.Contains(strings.Join(steps, "\n"), "finish") || strings.Contains(strings.Join(steps, "\n"), "make new passwords") {
		t.Errorf("a plan to finish what began: %q %v", steps, err)
	}
}

func TestReplicaPasswordsWithoutAReplicaIsNotAnError(t *testing.T) {
	f := withPasswords(t)
	if err := f.kube.CoreV1().ConfigMaps(storeNS).Delete(t.Context(), replica, metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := ReplicaPasswords().Run(t.Context(), f.env); err != nil {
		t.Error(err)
	}
	steps, err := ReplicaPasswords().Describe(t.Context(), f.env)
	if err != nil || len(steps) != 1 || !strings.Contains(steps[0], "nothing") {
		t.Errorf("%q %v", steps, err)
	}
}
