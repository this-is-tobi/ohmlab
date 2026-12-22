package rotate

import (
	"context"
	"errors"
	"io"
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

	"github.com/this-is-tobi/ohmlab/cli/internal/ui"
)

const (
	storeNS = "backups"
	replica = "store-replica"
	kvPath  = "secrets/stores/backups/replica"
)

// withReplica gives the cluster a store whose replica reads its key from
// Vault. VSO copies the key when the VaultStaticSecret is touched, and a copy
// works when the Secret holds the access key good.
func withReplica(t *testing.T, good string) *cluster {
	t.Helper()
	c := newCluster(t)
	c.SetKV(kvPath, map[string]any{"accessKey": "AK-leaked", "secretKey": "SK-leaked", "note": "kept"})
	meta := metav1.ObjectMeta{Namespace: storeNS, Name: replica}
	for _, o := range []runtime.Object{
		&corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{Namespace: storeNS, Name: replica, Labels: map[string]string{"ohmlab.fr/replica": "true"}},
			Data:       map[string]string{"store": "backups", "provider": "Somewhere", "bucket": "far-away", "targetSecret": replica + "-target"},
		},
		&corev1.Secret{ObjectMeta: metav1.ObjectMeta{Namespace: storeNS, Name: replica + "-target"},
			Data: map[string][]byte{"ACCESS_KEY": []byte("AK-leaked"), "SECRET_KEY": []byte("SK-leaked")}},
		&batchv1.CronJob{ObjectMeta: meta, Spec: batchv1.CronJobSpec{JobTemplate: batchv1.JobTemplateSpec{
			Spec: batchv1.JobSpec{Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "rclone"}}}}},
		}}},
	} {
		if err := c.kube.Tracker().Add(o); err != nil {
			t.Fatal(err)
		}
	}

	vss := func(name, path string) *unstructured.Unstructured {
		return &unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "secrets.hashicorp.com/v1beta1", "kind": "VaultStaticSecret",
			"metadata": map[string]any{"namespace": storeNS, "name": name},
			"spec":     map[string]any{"mount": "secrets", "path": path, "destination": map[string]any{"name": name}},
		}}
	}
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
		map[schema.GroupVersionResource]string{staticSecrets: "VaultStaticSecretList"},
		vss(replica+"-crypt", "stores/backups/crypt"), vss(replica+"-target", "stores/backups/replica"))
	dyn.PrependReactor("patch", "vaultstaticsecrets", func(a k8stesting.Action) (bool, runtime.Object, error) {
		if name := a.(k8stesting.PatchAction).GetName(); name != replica+"-target" {
			t.Errorf("the VaultStaticSecret %s was touched", name)
		}
		kv := c.KV(kvPath)
		s := c.target(t)
		s.Data = map[string][]byte{"ACCESS_KEY": []byte(kv["accessKey"].(string)), "SECRET_KEY": []byte(kv["secretKey"].(string))}
		return false, nil, c.kube.Tracker().Update(corev1.SchemeGroupVersion.WithResource("secrets"), s, storeNS)
	})
	c.env.Dynamic = dyn

	c.kube.PrependReactor("create", "jobs", func(a k8stesting.Action) (bool, runtime.Object, error) {
		j := a.(k8stesting.CreateAction).GetObject().(*batchv1.Job)
		outcome := batchv1.JobCondition{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}
		if string(c.target(t).Data["ACCESS_KEY"]) != good {
			outcome = batchv1.JobCondition{Type: batchv1.JobFailed, Status: corev1.ConditionTrue, Reason: "BackoffLimitExceeded"}
		}
		j.Status.Conditions = []batchv1.JobCondition{outcome}
		c.jobs = append(c.jobs, j)
		return true, j, c.kube.Tracker().Create(a.GetResource(), j, a.GetNamespace())
	})
	return c
}

func (c *cluster) target(t *testing.T) *corev1.Secret {
	t.Helper()
	o, err := c.kube.Tracker().Get(corev1.SchemeGroupVersion.WithResource("secrets"), storeNS, replica+"-target")
	if err != nil {
		t.Fatal(err)
	}
	return o.(*corev1.Secret).DeepCopy()
}

func (c *cluster) annotations(t *testing.T) map[string]string {
	t.Helper()
	o, err := c.env.Dynamic.Resource(staticSecrets).Namespace(storeNS).Get(context.Background(), replica+"-target", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return o.GetAnnotations()
}

// operator answers the questions with answers, then types secrets.
func (c *cluster) operator(answers string, secrets ...string) {
	c.env.UI = ui.New(ui.Options{Out: c.out, Err: c.out, In: strings.NewReader(answers), Mode: ui.Human, ReadPassword: func() ([]byte, error) {
		if len(secrets) == 0 {
			return nil, io.ErrUnexpectedEOF
		}
		s := secrets[0]
		secrets = secrets[1:]
		return []byte(s), nil
	}})
}

func TestCloudKeyStoresRefreshesAndProves(t *testing.T) {
	c := withReplica(t, "AK-new")
	c.operator("y\n", "AK-new", "SK-new")
	if err := CloudKey().Run(t.Context(), c.env); err != nil {
		t.Fatal(err)
	}
	if kv := c.KV(kvPath); kv["accessKey"] != "AK-new" || kv["secretKey"] != "SK-new" || kv["note"] != "kept" {
		t.Error("Vault must hold the new key, beside the path's other fields")
	}
	if a := c.annotations(t); a["ohmlab.fr/refresh"] == "" || a[unprovenKey] != "" {
		t.Errorf("annotations %v: want a refresh asked, and nothing left to prove", a)
	}
	if len(c.jobs) != 1 {
		t.Fatalf("%d copies ran, want 1", len(c.jobs))
	}
	j := c.jobs[0]
	if len(j.Spec.Template.Spec.Containers) != 1 || len(j.OwnerReferences) != 1 || j.OwnerReferences[0].Name != replica {
		t.Errorf("the copy is not the CronJob's: %+v", j.ObjectMeta)
	}
	left, err := c.kube.BatchV1().Jobs(storeNS).List(t.Context(), metav1.ListOptions{})
	if err != nil || len(left.Items) != 0 {
		t.Errorf("%d jobs left, %v", len(left.Items), err)
	}
	for _, v := range []string{"AK-new", "SK-new", "SK-leaked"} {
		if strings.Contains(c.out.String(), v) {
			t.Errorf("%s is printed", v)
		}
	}
}

// unchanged fails when Vault got a new version, or a copy ran.
func (c *cluster) unchanged(t *testing.T) {
	t.Helper()
	if kv := c.KV(kvPath); kv["accessKey"] != "AK-leaked" || kv["secretKey"] != "SK-leaked" {
		t.Error("Vault was written")
	}
	if slices.Contains(c.Calls(), "POST "+strings.Replace(kvPath, "secrets/", "secrets/data/", 1)) || len(c.jobs) != 0 || len(c.annotations(t)) != 0 {
		t.Error("something changed")
	}
}

func TestCloudKeyRefusesTheSameValueTwice(t *testing.T) {
	c := withReplica(t, "AK-new")
	c.operator("y\n", "AK-new", "AK-new")
	if err := CloudKey().Run(t.Context(), c.env); err == nil {
		t.Error("no error")
	}
	c.unchanged(t)
}

func TestCloudKeyRefusesTheKeyInUse(t *testing.T) {
	c := withReplica(t, "AK-new")
	c.operator("y\n", "AK-leaked", "SK-leaked")
	if err := CloudKey().Run(t.Context(), c.env); err == nil || strings.Contains(err.Error(), "SK-leaked") {
		t.Errorf("error %v, want one without the key", err)
	}
	c.unchanged(t)
}

func TestCloudKeyRefusesAnEmptyValue(t *testing.T) {
	c := withReplica(t, "AK-new")
	c.operator("y\n", "AK-new", "")
	if err := CloudKey().Run(t.Context(), c.env); err == nil {
		t.Error("no error")
	}
	c.unchanged(t)
}

func TestCloudKeyStopsWhenTheAnswerIsNo(t *testing.T) {
	c := withReplica(t, "AK-new")
	c.operator("n\n", "AK-new", "SK-new")
	if err := CloudKey().Run(t.Context(), c.env); err == nil {
		t.Error("no error: the run would be recorded as done")
	}
	c.unchanged(t)
}

func TestAFailedCopySaysSoAndCanRunAgain(t *testing.T) {
	c := withReplica(t, "AK-new")
	c.operator("y\n", "AK-mistyped", "SK-new")
	err := CloudKey().Run(t.Context(), c.env)
	if err == nil {
		t.Fatal("no error")
	}
	for _, want := range []string{"ohmlab rotate cloud-key", "kubectl logs -n " + storeNS + " job/" + c.jobs[0].Name} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error does not say %q: %v", want, err)
		}
	}
	c.env.Now = func() time.Time { return noon.Add(time.Minute) }
	// No to trying the stored key again, yes to having made a new one.
	c.operator("n\ny\n", "AK-new", "SK-new")
	if err := CloudKey().Run(t.Context(), c.env); err != nil {
		t.Fatal(err)
	}
	if c.KV(kvPath)["accessKey"] != "AK-new" {
		t.Error("Vault does not hold the good key")
	}
}

// A copy that failed for another reason, or that nobody waited for, must not
// cost another key at the provider.
func TestAKeyNotProvenYetCanBeTriedAgain(t *testing.T) {
	c := withReplica(t, "AK-new")
	refused := true
	c.kube.PrependReactor("create", "jobs", func(k8stesting.Action) (bool, runtime.Object, error) {
		if refused {
			return true, nil, errors.New("the API server is away")
		}
		return false, nil, nil
	})
	c.operator("y\n", "AK-new", "SK-new")
	if err := CloudKey().Run(t.Context(), c.env); err == nil {
		t.Fatal("no error")
	}
	refused = false
	c.operator("y\n") // types nothing
	if err := CloudKey().Run(t.Context(), c.env); err != nil {
		t.Fatal(err)
	}
	if a := c.annotations(t); a[unprovenKey] != "" {
		t.Error("the key is still marked as not proven")
	}
}

// The mark of an old run says nothing about a new leak.
func TestAnOldUnprovenKeyIsNotOffered(t *testing.T) {
	c := withReplica(t, "AK-new")
	c.operator("y\n", "AK-bad", "SK-bad")
	if err := CloudKey().Run(t.Context(), c.env); err == nil {
		t.Fatal("no error")
	}
	c.env.Now = func() time.Time { return noon.Add(25 * time.Hour) }
	c.operator("y\n", "AK-new", "SK-new")
	if err := CloudKey().Run(t.Context(), c.env); err != nil {
		t.Fatal(err)
	}
	if c.KV(kvPath)["accessKey"] != "AK-new" {
		t.Error("the old key was kept")
	}
}

func TestCloudKeyWithoutATerminalChangesNothing(t *testing.T) {
	c := withReplica(t, "AK-new")
	c.env.UI = ui.New(ui.Options{Out: c.out, Err: c.out, Mode: ui.JSON, Yes: true})
	if err := CloudKey().Run(t.Context(), c.env); err == nil || !strings.Contains(err.Error(), "terminal") {
		t.Errorf("error %v, want one asking for a terminal", err)
	}
	c.unchanged(t)
}

func TestCloudKeyWithoutAReplicaIsNotAnError(t *testing.T) {
	c := newCluster(t)
	if err := CloudKey().Run(t.Context(), c.env); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(c.out.String(), "no cloud replica") {
		t.Errorf("it does not say why nothing was done: %s", c.out)
	}
}

func TestCloudKeyDescribesEachReplica(t *testing.T) {
	c := withReplica(t, "AK-new")
	steps, err := CloudKey().Describe(t.Context(), c.env)
	if err != nil || !strings.Contains(strings.Join(steps, "\n"), "far-away") {
		t.Errorf("%v, %v", steps, err)
	}
	c.unchanged(t)
}
