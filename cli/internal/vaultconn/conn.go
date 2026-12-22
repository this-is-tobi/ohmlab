// Package vaultconn reaches a cluster's Vault from a workstation with nothing
// but the kubeconfig: a port-forward to its active pod, verified against the
// cluster's own CA.
package vaultconn

import (
	"context"
	"errors"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	"github.com/this-is-tobi/ohmlab/cli/internal/tlsaudit"
	"github.com/this-is-tobi/ohmlab/cli/internal/vault"
)

const (
	port = 8200
	// selector picks Vault's pods, not its configurer's or its jobs'.
	selector = "app.kubernetes.io/name=vault"
	// certSecret is bank-vaults' certificate Secret. It holds the CA's key too:
	// only the certificate is read from it.
	certSecret = "vault-tls"
)

// Open returns a client for the Vault of namespace, holding token. The returned
// func ends the port-forward.
func Open(ctx context.Context, cs kubernetes.Interface, forward tlsaudit.ForwardFunc, namespace, token string) (*vault.Client, func(), error) {
	pod, err := vaultPod(ctx, cs, namespace)
	if err != nil {
		return nil, nil, err
	}
	// The certificate is checked against the Service's name, which the
	// forward's local address does not carry.
	cfg := vault.ClientConfig{Address: fmt.Sprintf("http://vault.%s.svc.cluster.local:%d", namespace, port)}
	tls, err := cs.CoreV1().Secrets(namespace).Get(ctx, certSecret, metav1.GetOptions{})
	switch {
	case apierrors.IsNotFound(err):
	case err != nil:
		return nil, nil, fmt.Errorf("read Secret %s/%s: %w", namespace, certSecret, err)
	case len(tls.Data["ca.crt"]) == 0:
		return nil, nil, fmt.Errorf("Secret %s/%s has no ca.crt", namespace, certSecret)
	default:
		cfg.Address = fmt.Sprintf("https://vault.%s.svc.cluster.local:%d", namespace, port)
		cfg.CAPEM = tls.Data["ca.crt"]
	}

	dial, stop, err := forward(ctx, namespace, pod, port)
	if err != nil {
		return nil, nil, fmt.Errorf("port-forward to %s/%s: %w", namespace, pod, err)
	}
	cfg.Dial = dial
	client, err := vault.NewClient(cfg)
	if err != nil {
		stop()
		return nil, nil, err
	}
	client.UseToken(token)
	return client, stop, nil
}

// vaultPod is the active pod, or any ready one: a standby forwards to it.
func vaultPod(ctx context.Context, cs kubernetes.Interface, namespace string) (string, error) {
	pods, err := cs.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{LabelSelector: selector})
	if err != nil {
		return "", fmt.Errorf("list Vault's pods: %w", err)
	}
	ready := ""
	for i := range pods.Items {
		p := &pods.Items[i]
		if !isReady(p) {
			continue
		}
		if p.Labels["vault-active"] == "true" {
			return p.Name, nil
		}
		if ready == "" {
			ready = p.Name
		}
	}
	if ready == "" {
		return "", errors.New("no Vault pod is ready in " + namespace)
	}
	return ready, nil
}

func isReady(p *corev1.Pod) bool {
	for _, c := range p.Status.Conditions {
		if c.Type == corev1.PodReady {
			return c.Status == corev1.ConditionTrue
		}
	}
	return false
}
