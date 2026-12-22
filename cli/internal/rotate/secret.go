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
	"time"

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

// errUnknown is a write that may have landed, or may still: what it holds may
// be in the Secret, so nothing that depends on it may be undone.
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

// update makes one change to s, refused if the Secret changed since it was
// read, and returns what the Secret holds then. A stopped command does not cut
// the write short: its outcome would be unknown.
//
// It fails with errUnknown unless the API server refused the write.
func update(ctx context.Context, env Env, s *corev1.Secret, change func(*corev1.Secret)) (*corev1.Secret, error) {
	want := s.DeepCopy()
	change(want)
	ctx, stop := unstoppable(ctx, 30*time.Second)
	defer stop()
	_, writeErr := env.Kube.CoreV1().Secrets(s.Namespace).Update(ctx, want, metav1.UpdateOptions{})
	got, readErr := unsealSecret(ctx, env)
	switch {
	case readErr != nil:
		return nil, errors.Join(errUnknown, writeErr, readErr)
	case sameChange(s.Data, want.Data, got.Data):
		return got, nil
	case refusedWrite(writeErr):
		return nil, fmt.Errorf("write Secret %s/%s: %w", s.Namespace, s.Name, writeErr)
	default:
		return nil, errors.Join(errUnknown, writeErr)
	}
}

// sameChange reports whether got holds every key that differs between before
// and want as want has it. Another writer may have changed the others since.
func sameChange(before, want, got map[string][]byte) bool {
	for k, v := range want {
		if old, ok := before[k]; ok && bytes.Equal(old, v) {
			continue
		}
		if now, ok := got[k]; !ok || !bytes.Equal(now, v) {
			return false
		}
	}
	for k := range before {
		_, wanted := want[k]
		if _, there := got[k]; !wanted && there {
			return false
		}
	}
	return true
}

// refusedWrite reports whether the API server answered that it did not write.
func refusedWrite(err error) bool {
	return apierrors.IsConflict(err) || apierrors.IsForbidden(err) || apierrors.IsUnauthorized(err) ||
		apierrors.IsInvalid(err) || apierrors.IsBadRequest(err) || apierrors.IsNotFound(err)
}

// unstoppable is for what has to go to its end once begun, or be undone, even
// when the command is being stopped.
func unstoppable(ctx context.Context, limit time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), limit)
}
