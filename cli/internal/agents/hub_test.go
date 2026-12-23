package agents

import (
	"crypto/x509"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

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
