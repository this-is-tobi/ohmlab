// Package agentstest stands in for the two ends of an agent: the hub's
// declarations, and the cluster the agent runs on.
package agentstest

import (
	"fmt"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

const (
	// HubNamespace is where the hub's Argo CD is, AgentNamespace the agent.
	HubNamespace   = "argocd"
	AgentNamespace = "argocd-remote"

	agentName = "argocd-agent.argoproj-labs.io/agent-name"
	workload  = "argocd-agent-agent"
	client    = "argocd-agent-client-tls"
	principal = "argocd-agent-principal"

	// SigningKey is the VaultPKISecret of the key the principal signs logins
	// with.
	SigningKey = "argocd-agent-jwt"
)

// PKISecrets is the resource VSO gets certificates for.
var PKISecrets = schema.GroupVersionResource{Group: "secrets.hashicorp.com", Version: "v1beta1", Resource: "vaultpkisecrets"}

// Hub is the API of a hub that declares clusters, whose principal runs on kube.
// Issue makes a certificate for a cluster and returns its serial number.
func Hub(t testing.TB, kube *fake.Clientset, issue func(cluster string) (string, error), clusters ...string) *dynamicfake.FakeDynamicClient {
	var objs []runtime.Object
	for _, c := range clusters {
		objs = append(objs, certificate("cluster-"+c, HubNamespace, c, map[string]any{agentName: c}))
	}
	dyn := vso(t, issue, objs...)
	if len(clusters) > 0 {
		Principal(t, kube, dyn, HubNamespace)
	}
	return dyn
}

// Principal runs a hub's principal, which another signing key restarts.
func Principal(t testing.TB, kube *fake.Clientset, dyn *dynamicfake.FakeDynamicClient, namespace string) {
	n := 0
	key := certificate(SigningKey, namespace, SigningKey, nil)
	start := func() {
		n++
		key.Object["status"] = map[string]any{"serialNumber": fmt.Sprintf("key:%02d", n), "valid": true}
		name := fmt.Sprintf("%s-%d", principal, n)
		if err := kube.Tracker().Add(&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace, UID: types.UID(name), Labels: map[string]string{"app.kubernetes.io/name": principal}},
			Status: corev1.PodStatus{Phase: corev1.PodRunning, Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}}}}); err != nil {
			t.Fatal(err)
		}
	}
	start()
	if err := dyn.Tracker().Create(PKISecrets, key.DeepCopy(), namespace); err != nil {
		t.Fatal(err)
	}
	dyn.PrependReactor("patch", PKISecrets.Resource, func(a k8stesting.Action) (bool, runtime.Object, error) {
		if a.(k8stesting.PatchAction).GetName() != SigningKey {
			return false, nil, nil
		}
		if err := kube.Tracker().Delete(corev1.SchemeGroupVersion.WithResource("pods"), namespace, fmt.Sprintf("%s-%d", principal, n)); err != nil {
			t.Error(err)
		}
		start()
		return true, key.DeepCopy(), dyn.Tracker().Update(PKISecrets, key.DeepCopy(), namespace)
	})
}

// Agent is the API of a cluster whose agent is ready.
func Agent(t testing.TB, issue func(cluster string) (string, error), cluster string) (*fake.Clientset, *dynamicfake.FakeDynamicClient) {
	labels := map[string]string{"app.kubernetes.io/name": workload}
	return fake.NewClientset(
		&appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: workload, Namespace: AgentNamespace, Labels: map[string]string{agentName: cluster}}},
		&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: workload + "-1", Namespace: AgentNamespace, Labels: labels},
			Status: corev1.PodStatus{Phase: corev1.PodRunning, Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}}}},
	), vso(t, issue, certificate(client, AgentNamespace, cluster, nil))
}

func certificate(name, namespace, cluster string, labels map[string]any) *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "secrets.hashicorp.com/v1beta1", "kind": "VaultPKISecret",
		"metadata": map[string]any{"name": name, "namespace": namespace},
		"spec": map[string]any{"mount": "pki-agents", "role": cluster, "commonName": cluster,
			"destination": map[string]any{"name": name, "labels": labels}},
	}}
}

// vso serves VaultPKISecrets as VSO keeps them: each has a certificate, and
// gets another when it is patched.
func vso(t testing.TB, issue func(cluster string) (string, error), objs ...runtime.Object) *dynamicfake.FakeDynamicClient {
	sync := func(o *unstructured.Unstructured) {
		cluster, _, _ := unstructured.NestedString(o.Object, "spec", "commonName")
		serial, err := issue(cluster)
		if err != nil {
			_ = unstructured.SetNestedField(o.Object, false, "status", "valid")
			_ = unstructured.SetNestedField(o.Object, err.Error(), "status", "error")
			return
		}
		o.Object["status"] = map[string]any{"serialNumber": serial, "valid": true}
	}
	for _, o := range objs {
		sync(o.(*unstructured.Unstructured))
	}
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
		map[schema.GroupVersionResource]string{PKISecrets: "VaultPKISecretList"}, objs...)
	dyn.PrependReactor("patch", PKISecrets.Resource, func(a k8stesting.Action) (bool, runtime.Object, error) {
		p := a.(k8stesting.PatchAction)
		if p.GetPatchType() != types.MergePatchType {
			t.Errorf("patch of type %s", p.GetPatchType())
		}
		got, err := dyn.Tracker().Get(PKISecrets, p.GetNamespace(), p.GetName())
		if err != nil {
			return true, nil, err
		}
		o := got.(*unstructured.Unstructured).DeepCopy()
		sync(o)
		return true, o, dyn.Tracker().Update(PKISecrets, o, p.GetNamespace())
	})
	return dyn
}
