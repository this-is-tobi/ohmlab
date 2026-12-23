package agents

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"

	"github.com/this-is-tobi/ohmlab/cli/internal/vault"
)

const (
	// ClientSecret is the Secret of the agent's certificate, and the
	// VaultPKISecret that renews it.
	ClientSecret = "argocd-agent-client-tls"
	// agentWorkload is the agent's Deployment, and its pods' name label.
	agentWorkload = "argocd-agent-agent"
	// notTakenOver is what CertificateFromVSO says of a certificate VSO did not
	// get, once it has one of its own.
	notTakenOver = "VSO has not taken over the certificate placed there"
	// renewRequested is the annotation a new certificate is asked with: VSO
	// syncs when any of them changes, and Argo CD does not see a difference.
	renewRequested = "ohmlab.fr/renew-requested"
)

var errNoAgent = errors.New("no agent runs there")

// poll is the pause between two looks at a cluster.
var poll = 2 * time.Second

// Remote is a cluster an agent runs on, or will.
type Remote struct {
	Kube      kubernetes.Interface
	Dynamic   dynamic.Interface
	Namespace string // the agent's
}

// Cluster is the name the agent goes by, empty without an agent.
func (r Remote) Cluster(ctx context.Context) (string, error) {
	d, err := r.Kube.AppsV1().Deployments(r.Namespace).Get(ctx, agentWorkload, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read the agent: %w", err)
	}
	return d.Labels[agentName], nil
}

// Find looks for the agent of a cluster in every namespace, and returns it with
// the name it goes by.
func Find(ctx context.Context, kube kubernetes.Interface, dyn dynamic.Interface) (Remote, string, error) {
	all, err := kube.AppsV1().Deployments(metav1.NamespaceAll).List(ctx, metav1.ListOptions{LabelSelector: agentName})
	if err != nil {
		return Remote{}, "", fmt.Errorf("look for the agent: %w", err)
	}
	var found, names []string
	for _, d := range all.Items {
		if d.Name == agentWorkload {
			found, names = append(found, d.Namespace), append(names, d.Labels[agentName])
		}
	}
	switch len(found) {
	case 0:
		return Remote{}, "", errNoAgent
	case 1:
		return Remote{Kube: kube, Dynamic: dyn, Namespace: found[0]}, names[0], nil
	}
	return Remote{}, "", fmt.Errorf("several agents run there: %s", strings.Join(names, ", "))
}

// Connected returns nil when the agent talks to the hub, else why not. The
// agent is ready only while the hub answers it, and its probe sees a change
// within half a minute.
func (r Remote) Connected(ctx context.Context) error {
	pods, err := r.Kube.CoreV1().Pods(r.Namespace).List(ctx, metav1.ListOptions{LabelSelector: "app.kubernetes.io/name=" + agentWorkload})
	if err != nil {
		return fmt.Errorf("list the agent's pods: %w", err)
	}
	why := errNoAgent
	for _, p := range pods.Items {
		if p.DeletionTimestamp != nil {
			continue
		}
		if ready(p) {
			return nil
		}
		why = notReady(p)
	}
	return why
}

// StaysConnected waits until the agent has been connected for a whole stretch.
// One look is not enough: its probe takes time to see that the hub refuses it.
func (r Remote) StaysConnected(ctx context.Context, stretch time.Duration) error {
	var since time.Time
	for {
		why := r.Connected(ctx)
		switch now := time.Now(); {
		case why != nil:
			since = time.Time{}
		case since.IsZero():
			since = now
		}
		if why == nil && time.Since(since) >= stretch {
			return nil
		}
		select {
		case <-ctx.Done():
			if why == nil {
				why = errors.New("the agent is connected, but not for long enough to be sure")
			}
			return errors.Join(why, ctx.Err())
		case <-time.After(poll):
		}
	}
}

func ready(p corev1.Pod) bool {
	for _, c := range p.Status.Conditions {
		if c.Type == corev1.PodReady {
			return c.Status == corev1.ConditionTrue
		}
	}
	return false
}

func notReady(p corev1.Pod) error {
	for _, c := range p.Status.ContainerStatuses {
		if w := c.State.Waiting; w != nil {
			return fmt.Errorf("the agent does not start: %s", w.Reason)
		}
	}
	if p.Status.Phase != corev1.PodRunning {
		return fmt.Errorf("the agent does not start: its pod is %s", p.Status.Phase)
	}
	return errors.New("the agent runs but does not reach the hub")
}

// restart replaces the agent's pods. Its Deployment makes new ones.
func (r Remote) restart(ctx context.Context) error {
	pods, err := r.Kube.CoreV1().Pods(r.Namespace).List(ctx, metav1.ListOptions{LabelSelector: "app.kubernetes.io/name=" + agentWorkload})
	if err != nil {
		return fmt.Errorf("list the agent's pods: %w", err)
	}
	for _, p := range pods.Items {
		if err := r.Kube.CoreV1().Pods(r.Namespace).Delete(ctx, p.Name, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
			return fmt.Errorf("restart the agent: %w", err)
		}
	}
	return nil
}

// Certificate is the one the agent uses, nil without one.
func (r Remote) Certificate(ctx context.Context) (*x509.Certificate, error) {
	s, err := r.Kube.CoreV1().Secrets(r.Namespace).Get(ctx, ClientSecret, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the agent's certificate: %w", err)
	}
	cert, err := vault.ParseCertificate(s.Data[corev1.TLSCertKey])
	if err != nil {
		return nil, fmt.Errorf("read the agent's certificate: %w", err)
	}
	return cert, nil
}

// CertificateFromVSO reports whether the agent uses a certificate VSO got, and
// so will renew. When not, it says what VSO waits for.
func (r Remote) CertificateFromVSO(ctx context.Context) (bool, string, error) {
	o, err := r.Dynamic.Resource(pkiSecrets).Namespace(r.Namespace).Get(ctx, ClientSecret, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return false, "the VaultPKISecret " + ClientSecret + " has not arrived there yet", nil
	}
	if err != nil {
		return false, "", fmt.Errorf("read the VaultPKISecret %s: %w", ClientSecret, err)
	}
	cert, err := r.Certificate(ctx)
	if err != nil {
		return false, "", err
	}
	s := statusOf(o)
	switch {
	case !s.valid:
		return false, s.why, nil
	case cert == nil || vault.SerialNumber(cert) != s.serial:
		return false, notTakenOver, nil
	}
	return true, "", nil
}

// pkiStatus is what VSO says of a certificate.
type pkiStatus struct {
	serial string
	valid  bool
	why    string // when it is not
}

func statusOf(o *unstructured.Unstructured) pkiStatus {
	s := pkiStatus{why: "VSO has not answered yet"}
	s.serial, _, _ = unstructured.NestedString(o.Object, "status", "serialNumber")
	s.valid, _, _ = unstructured.NestedBool(o.Object, "status", "valid")
	if reason, _, _ := unstructured.NestedString(o.Object, "status", "error"); reason != "" {
		s.why = "VSO: " + reason
	}
	conditions, _, _ := unstructured.NestedSlice(o.Object, "status", "conditions")
	for _, c := range conditions {
		c, _ := c.(map[string]any)
		if message, _ := c["message"].(string); c["type"] == "SecretSynced" && c["status"] == "False" && message != "" {
			s.why = "VSO: " + message
		}
	}
	return s
}

// Serial is the serial number of the certificate VSO last got the agent.
func (r Remote) Serial(ctx context.Context) (string, error) {
	return Serial(ctx, r.Dynamic, r.Namespace, ClientSecret)
}

// Serial is the serial number of the certificate VSO last got, empty before the
// first.
func Serial(ctx context.Context, dyn dynamic.Interface, namespace, name string) (string, error) {
	o, err := dyn.Resource(pkiSecrets).Namespace(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return "", fmt.Errorf("read the certificate %s/%s: %w", namespace, name, err)
	}
	return statusOf(o).serial, nil
}

// requestRenewal makes VSO get another certificate.
func requestRenewal(ctx context.Context, dyn dynamic.Interface, namespace, name string, now time.Time) error {
	patch, err := json.Marshal(map[string]any{"metadata": map[string]any{"annotations": map[string]string{renewRequested: now.UTC().Format(time.RFC3339Nano)}}})
	if err != nil {
		return err
	}
	_, err = dyn.Resource(pkiSecrets).Namespace(namespace).Patch(ctx, name, types.MergePatchType, patch, metav1.PatchOptions{})
	return err
}

// Renew makes VSO replace a certificate, waits for the new one and returns its
// serial number.
func Renew(ctx context.Context, dyn dynamic.Interface, namespace, name string, now time.Time) (string, error) {
	fail := func(err error) (string, error) {
		return "", fmt.Errorf("renew the certificate %s/%s: %w", namespace, name, err)
	}
	client := dyn.Resource(pkiSecrets).Namespace(namespace)
	before, err := client.Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return fail(err)
	}
	old := statusOf(before).serial
	if err := requestRenewal(ctx, dyn, namespace, name, now); err != nil {
		return fail(err)
	}
	why := "VSO has not answered yet"
	for {
		o, err := client.Get(ctx, name, metav1.GetOptions{})
		switch {
		case err != nil:
			why = err.Error()
		default:
			s := statusOf(o)
			if s.valid && s.serial != "" && s.serial != old {
				return s.serial, nil
			}
			if !s.valid {
				why = s.why
			}
		}
		select {
		case <-ctx.Done():
			return fail(fmt.Errorf("no new one came: %s", why))
		case <-time.After(poll):
		}
	}
}
