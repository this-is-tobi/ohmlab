package rotate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/this-is-tobi/ohmlab/cli/internal/breakglass"
)

// bank-vaults keeps Vault's root token and unseal keys in this Secret, and
// reads it whenever it needs them.
const (
	vaultNamespace = breakglass.VaultNamespace
	unsealName     = breakglass.VaultSecret
	rootKey        = "vault-root"
	unsealPrefix   = "vault-unseal-"
)

// errUnknown is a write whose outcome could not be read back: what it holds
// may be in the Secret, so nothing that depends on it may be undone.
var errUnknown = errors.New("cannot tell whether the Secret was written")

// unsealSecret reads bank-vaults' Secret, and checks it can be worked with.
func unsealSecret(ctx context.Context, env Env) (*corev1.Secret, error) {
	const at = vaultNamespace + "/" + unsealName
	s, err := env.Kube.CoreV1().Secrets(vaultNamespace).Get(ctx, unsealName, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil, fmt.Errorf("no Secret %s: only a Vault that bank-vaults unseals from the cluster is supported", at)
	}
	if err != nil {
		return nil, fmt.Errorf("read Secret %s: %w", at, err)
	}
	if len(s.Data[rootKey]) == 0 {
		return nil, fmt.Errorf("Secret %s has no %s", at, rootKey)
	}
	if len(shares(s, "")) == 0 {
		return nil, fmt.Errorf("Secret %s has no %s<n>", at, unsealPrefix)
	}
	return s, nil
}

// shares returns the unseal keys stored under <prefix>vault-unseal-<n>, in
// the order of n.
func shares(s *corev1.Secret, prefix string) []string {
	byN := map[int]string{}
	for k, v := range s.Data {
		if rest, ok := strings.CutPrefix(k, prefix+unsealPrefix); ok {
			if n, err := strconv.Atoi(rest); err == nil {
				byN[n] = string(v)
			}
		}
	}
	out := make([]string, 0, len(byN))
	for _, n := range slices.Sorted(maps.Keys(byN)) {
		out = append(out, byN[n])
	}
	return out
}

// update writes s, refused if the Secret changed since it was read, and reads
// it back. What the Secret holds decides, not the answer to the write, which
// can be lost: it fails with errUnknown when that cannot be read.
func update(ctx context.Context, env Env, s *corev1.Secret) (*corev1.Secret, error) {
	_, writeErr := env.Kube.CoreV1().Secrets(s.Namespace).Update(ctx, s, metav1.UpdateOptions{})
	// The write may have landed though the command is being stopped.
	ctx, stop := afterwards(ctx)
	defer stop()
	got, readErr := unsealSecret(ctx, env)
	switch {
	case readErr != nil:
		return nil, errors.Join(errUnknown, writeErr, readErr)
	case maps.EqualFunc(got.Data, s.Data, bytes.Equal):
		return got, nil
	case writeErr != nil:
		return nil, fmt.Errorf("write Secret %s/%s: %w", s.Namespace, s.Name, writeErr)
	default:
		return nil, fmt.Errorf("Secret %s/%s changed right after it was written", s.Namespace, s.Name)
	}
}
