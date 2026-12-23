package agents

import (
	"context"
	"crypto/x509"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/this-is-tobi/ohmlab/cli/internal/agents/agentstest"
	"github.com/this-is-tobi/ohmlab/cli/internal/vault/vaulttest"
)

const ns = "argocd-system"

// pkiSecret is a VaultPKISecret; labels are those of the Secret it writes.
func pkiSecret(name string, labels map[string]any) *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "secrets.hashicorp.com/v1beta1", "kind": "VaultPKISecret",
		"metadata": map[string]any{"name": name, "namespace": ns, "generation": int64(1)},
		"spec":     map[string]any{"mount": "pki-agents", "role": "x", "destination": map[string]any{"name": name, "labels": labels}},
	}}
}

func clusterSecret(name string) *unstructured.Unstructured {
	return pkiSecret("cluster-"+name, map[string]any{"argocd.argoproj.io/secret-type": "cluster", agentName: name})
}

func dynamicWith(objs ...runtime.Object) *dynamicfake.FakeDynamicClient {
	return dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), map[schema.GroupVersionResource]string{
		pkiSecrets: "VaultPKISecretList", applications: "ApplicationList"}, objs...)
}

func TestDeclaredListsTheClustersWithAnAgent(t *testing.T) {
	dyn := dynamicWith(clusterSecret("prod"), clusterSecret("eu"), pkiSecret("argocd-agent-principal-tls", nil))
	got, err := Declared(t.Context(), dyn)
	if err != nil {
		t.Fatal(err)
	}
	want := []Cluster{{Name: "eu", Namespace: ns, Secret: "cluster-eu", Mount: "pki-agents"}, {Name: "prod", Namespace: ns, Secret: "cluster-prod", Mount: "pki-agents"}}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestAHubWithoutVSODeclaresNone(t *testing.T) {
	dyn := dynamicWith()
	dyn.PrependReactor("list", "vaultpkisecrets", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewNotFound(schema.GroupResource{Group: pkiSecrets.Group, Resource: pkiSecrets.Resource}, "")
	})
	got, err := Declared(t.Context(), dyn)
	if err != nil || len(got) != 0 {
		t.Errorf("got %v and %v", got, err)
	}
}

func TestIssuedToKeepsTheExactNameAndWhatStillWorks(t *testing.T) {
	s := vaulttest.New(t, vaulttest.Options{})
	s.AddAgentCluster(t, "prod")
	mine, over := s.IssueFor(t, "prod", time.Hour), s.IssueFor(t, "prod", -time.Second)
	others := []*x509.Certificate{s.IssueFor(t, "prod-eu", time.Hour), s.IssueFor(t, "eu", time.Hour)}
	got := IssuedTo(append(others, over, mine), "prod", time.Now())
	if len(got) != 1 || !got[0].Equal(mine) {
		t.Errorf("got %d certificates, want the one of prod that still works", len(got))
	}
}

func TestFingerprintIsWhatThePrincipalCompares(t *testing.T) {
	s := vaulttest.New(t, vaulttest.Options{})
	s.AddAgentCluster(t, "prod")
	got := Fingerprint(s.IssueFor(t, "prod", time.Hour))
	if len(got) != 64 || strings.ToUpper(got) != got || strings.Contains(got, ":") {
		t.Errorf("got %q", got)
	}
}

func TestBlockAddsToTheListAndDropsNothing(t *testing.T) {
	s := vaulttest.New(t, vaulttest.Options{})
	s.AddAgentCluster(t, "prod")
	kube := fake.NewClientset()
	first, second := s.IssueFor(t, "prod", time.Hour), s.IssueFor(t, "prod", time.Hour)
	for _, c := range []*x509.Certificate{first, second} {
		if err := Block(t.Context(), kube, ns, "prod", []*x509.Certificate{c}); err != nil {
			t.Fatal(err)
		}
	}
	if err := Block(t.Context(), kube, ns, "prod", nil); err != nil {
		t.Fatal(err)
	}
	cm, err := kube.CoreV1().ConfigMaps(ns).Get(t.Context(), "argocd-agent-tls-blocklist", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(cm.Data) != 2 {
		t.Errorf("got %d entries, want 2", len(cm.Data))
	}
	for _, c := range []*x509.Certificate{first, second} {
		if want := fmt.Sprintf("prod, until %s", c.NotAfter.UTC().Format(time.RFC3339)); cm.Data[Fingerprint(c)] != want {
			t.Errorf("got %q, want %q", cm.Data[Fingerprint(c)], want)
		}
	}
}

func TestEndSessionsWaitsForAPrincipalWithAnotherKey(t *testing.T) {
	poll = time.Millisecond
	kube, dyn := fake.NewClientset(), dynamicWith()
	agentstest.Principal(t, kube, dyn, ns)
	if err := EndSessions(t.Context(), kube, dyn, ns, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got, err := Serial(t.Context(), dyn, ns, agentstest.SigningKey); err != nil || got != "key:02" {
		t.Errorf("the signing key is %s, %v", got, err)
	}
}

// Until the old principal is gone, a login made before still works.
func TestSessionsAreNotOverBeforeThePrincipalIsReplaced(t *testing.T) {
	poll = time.Millisecond
	pod := func(uid string, ready corev1.ConditionStatus) *corev1.Pod {
		return &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: uid, Namespace: ns, UID: types.UID(uid), Labels: map[string]string{"app.kubernetes.io/name": principalName}},
			Status: corev1.PodStatus{Phase: corev1.PodRunning, Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: ready}}}}
	}
	for name, tc := range map[string]struct {
		oldLeaves bool
		fresh     *corev1.Pod
		want      string
	}{
		"nothing restarts it":      {want: "still runs with the old key"},
		"both run":                 {fresh: pod("new", corev1.ConditionTrue), want: "still runs with the old key"},
		"the new one is not ready": {oldLeaves: true, fresh: pod("new", corev1.ConditionFalse), want: "not ready"},
		"no new one comes":         {oldLeaves: true, want: "not ready"},
	} {
		t.Run(name, func(t *testing.T) {
			kube, dyn := fake.NewClientset(pod("old", corev1.ConditionTrue)), dynamicWith(synced(pkiSecret(agentstest.SigningKey, nil), "aa:01", true, ""))
			dyn.PrependReactor("patch", pkiSecrets.Resource, func(k8stesting.Action) (bool, runtime.Object, error) {
				if tc.oldLeaves {
					_ = kube.Tracker().Delete(corev1.SchemeGroupVersion.WithResource("pods"), ns, "old")
				}
				if tc.fresh != nil {
					_ = kube.Tracker().Add(tc.fresh)
				}
				return false, nil, nil
			})
			vso(t, dyn, agentstest.SigningKey, "aa:02", true, "")
			ctx, stop := context.WithTimeout(t.Context(), 200*time.Millisecond)
			defer stop()
			if err := EndSessions(ctx, kube, dyn, ns, time.Now()); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("got %v, want it to say %q", err, tc.want)
			}
		})
	}
}

// The ones Kubernetes evicted stay listed long after a rollout.
func TestAPrincipalThatEndedLongAgoIsNotWaitedFor(t *testing.T) {
	poll = time.Millisecond
	for _, phase := range []corev1.PodPhase{corev1.PodFailed, corev1.PodSucceeded} {
		ended := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "evicted", Namespace: ns, UID: "evicted", Labels: map[string]string{"app.kubernetes.io/name": principalName}},
			Status: corev1.PodStatus{Phase: phase}}
		kube, dyn := fake.NewClientset(ended), dynamicWith()
		agentstest.Principal(t, kube, dyn, ns)
		ctx, stop := context.WithTimeout(t.Context(), 200*time.Millisecond)
		if err := EndSessions(ctx, kube, dyn, ns, time.Now()); err != nil {
			t.Errorf("%s: %v", phase, err)
		}
		stop()
	}
}
