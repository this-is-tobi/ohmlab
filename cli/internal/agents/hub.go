// Package agents knows both ends of an argocd-agent: what the hub declares of
// its remote clusters, and the agent that runs on each of them.
package agents

import (
	"cmp"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
)

const (
	// agentName is the label that says which cluster an agent, or a cluster's
	// Secret on the hub, stands for.
	agentName = "argocd-agent.argoproj-labs.io/agent-name"
	// blocklist is the ConfigMap of the certificates the principal refuses.
	blocklist = "argocd-agent-tls-blocklist"
	// signingKey is the VaultPKISecret of the key the principal signs the
	// agents' logins with.
	signingKey = "argocd-agent-jwt"
)

var (
	pkiSecrets   = schema.GroupVersionResource{Group: "secrets.hashicorp.com", Version: "v1beta1", Resource: "vaultpkisecrets"}
	applications = schema.GroupVersionResource{Group: "argoproj.io", Version: "v1alpha1", Resource: "applications"}
)

// Cluster is a remote cluster the hub reaches through its agent.
type Cluster struct {
	Name, Namespace string
	Secret          string // the VaultPKISecret, and the Secret it writes
	Mount           string // the PKI engine
}

// Declared lists the clusters the hub declares with an agent, by name.
func Declared(ctx context.Context, dyn dynamic.Interface) ([]Cluster, error) {
	all, err := dyn.Resource(pkiSecrets).List(ctx, metav1.ListOptions{})
	if apierrors.IsNotFound(err) {
		return nil, nil // no VSO, so no agent
	}
	if err != nil {
		return nil, fmt.Errorf("list the VaultPKISecrets: %w", err)
	}
	var out []Cluster
	for _, o := range all.Items {
		labels, _, _ := unstructured.NestedStringMap(o.Object, "spec", "destination", "labels")
		if labels[agentName] == "" {
			continue
		}
		mount, _, _ := unstructured.NestedString(o.Object, "spec", "mount")
		out = append(out, Cluster{Name: labels[agentName], Namespace: o.GetNamespace(), Secret: o.GetName(), Mount: mount})
	}
	slices.SortFunc(out, func(a, b Cluster) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}

// Fingerprint names a certificate as the principal does in its blocklist.
func Fingerprint(cert *x509.Certificate) string {
	return fmt.Sprintf("%X", sha256.Sum256(cert.Raw))
}

// IssuedTo keeps a cluster's certificates that have not run out.
func IssuedTo(certs []*x509.Certificate, cluster string, now time.Time) []*x509.Certificate {
	var out []*x509.Certificate
	for _, c := range certs {
		if !c.IsCA && c.Subject.CommonName == cluster && now.Before(c.NotAfter) {
			out = append(out, c)
		}
	}
	return out
}

// Block makes the principal refuse a cluster's certificates, at once and until
// they run out. What the list already holds stays in it.
func Block(ctx context.Context, kube kubernetes.Interface, namespace, cluster string, certs []*x509.Certificate) error {
	if len(certs) == 0 {
		return nil
	}
	data := map[string]string{}
	for _, c := range certs {
		data[Fingerprint(c)] = fmt.Sprintf("%s, until %s", cluster, c.NotAfter.UTC().Format(time.RFC3339))
	}
	cms := kube.CoreV1().ConfigMaps(namespace)
	_, err := cms.Create(ctx, &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: blocklist, Namespace: namespace}, Data: data}, metav1.CreateOptions{})
	if apierrors.IsAlreadyExists(err) {
		patch, merr := json.Marshal(map[string]any{"data": data})
		if merr != nil {
			return merr
		}
		_, err = cms.Patch(ctx, blocklist, types.MergePatchType, patch, metav1.PatchOptions{})
	}
	if err != nil {
		return fmt.Errorf("block the certificates of %s: %w", cluster, err)
	}
	return nil
}

// Blocked reports whether the principal refuses a certificate.
func Blocked(ctx context.Context, kube kubernetes.Interface, namespace string, cert *x509.Certificate) (bool, error) {
	cm, err := kube.CoreV1().ConfigMaps(namespace).Get(ctx, blocklist, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read the certificates the hub refuses: %w", err)
	}
	_, blocked := cm.Data[Fingerprint(cert)]
	return blocked, nil
}

// EndSessions makes the principal refuse every login it has given: another key
// to sign them, which it reads as it starts. VSO restarts it, and the agents log
// in again.
func EndSessions(ctx context.Context, kube kubernetes.Interface, dyn dynamic.Interface, namespace string, now time.Time) error {
	list := func() ([]corev1.Pod, error) {
		pods, err := kube.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{LabelSelector: "app.kubernetes.io/name=" + principalName})
		if err != nil {
			return nil, fmt.Errorf("list the pods of the hub's principal: %w", err)
		}
		// Evicted ones stay listed long after a rollout.
		return slices.DeleteFunc(pods.Items, func(p corev1.Pod) bool {
			return p.Status.Phase == corev1.PodFailed || p.Status.Phase == corev1.PodSucceeded
		}), nil
	}
	before, err := list()
	if err != nil {
		return err
	}
	old := map[types.UID]bool{}
	for _, p := range before {
		old[p.UID] = true
	}
	if _, err := Renew(ctx, dyn, namespace, signingKey, now); err != nil {
		return err
	}
	for {
		pods, err := list()
		why := "the hub's principal is not ready"
		switch {
		case err != nil:
			why = err.Error()
		case slices.ContainsFunc(pods, func(p corev1.Pod) bool { return old[p.UID] }):
			why = "the hub's principal still runs with the old key"
		case slices.ContainsFunc(pods, ready):
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%s: %w", why, ctx.Err())
		case <-time.After(poll):
		}
	}
}
