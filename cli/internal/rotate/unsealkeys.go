package rotate

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	corev1 "k8s.io/api/core/v1"

	"github.com/this-is-tobi/ohmlab/cli/internal/breakglass"
	"github.com/this-is-tobi/ohmlab/cli/internal/vault"
)

const nextPrefix = breakglass.NextPrefix

// UnsealKeys replaces Vault's unseal keys, then its encryption key.
//
// Between the moment Vault switches and the moment the Secret says so, no
// Vault pod can be unsealed from it. The new keys are therefore staged in the
// Secret first, and a run that finds staged keys asks Vault which set it takes.
func UnsealKeys() Item {
	return Item{
		Name:     "unseal-keys",
		Summary:  "new unseal keys for Vault, then a new encryption key",
		Describe: describeUnsealKeys,
		Run:      rotateUnsealKeys,
	}
}

func describeUnsealKeys(ctx context.Context, env Env) ([]string, error) {
	s, c, stop, err := vaultAsRoot(ctx, env)
	if err != nil {
		return nil, err
	}
	defer stop()
	var steps []string
	if len(shares(s, nextPrefix)) > 0 {
		steps = append(steps, "finish the run that stopped: ask Vault which keys it takes, and keep those")
	} else if _, err := readyToRekey(ctx, c, s); err != nil {
		return nil, err
	}
	return append(steps,
		"make new unseal keys with the stored ones",
		fmt.Sprintf("store them in Secret %s/%s before Vault switches to them", vaultNamespace, unsealName),
		fmt.Sprintf("keep the old ones there for %d days, for the snapshots taken with them", int(breakglass.KeepUnsealKeys.Hours()/24)),
		"rotate the key Vault encrypts new data with",
	), nil
}

// readyToRekey checks that the Secret holds every key and nobody else is
// replacing them.
func readyToRekey(ctx context.Context, c *vault.Client, s *corev1.Secret) (vault.SealStatus, error) {
	seal, err := c.SealStatus(ctx)
	if err != nil {
		return seal, err
	}
	if n := len(shares(s, "")); n != seal.Shares {
		return seal, fmt.Errorf("Secret %s/%s holds %d unseal keys, but Vault has %d", vaultNamespace, unsealName, n, seal.Shares)
	}
	running, err := c.RekeyRunning(ctx)
	if err == nil && running {
		err = fmt.Errorf("rekey: %w, then cancel it", vault.ErrAttemptRunning)
	}
	return seal, err
}

func rotateUnsealKeys(ctx context.Context, env Env) error {
	s, c, stop, err := vaultAsRoot(ctx, env)
	if err != nil {
		return err
	}
	defer stop()

	live := false
	if len(shares(s, nextPrefix)) > 0 {
		step := env.UI.Step("Finish the run that stopped")
		s, live, err = settle(ctx, env, c, s)
		if step.Done(err) != nil {
			return err
		}
	}
	if !live {
		step := env.UI.Step("Make new unseal keys")
		s, err = rekey(ctx, env, c, s)
		if step.Done(err) != nil {
			return err
		}
	}

	step := env.UI.Step("Store them as the keys in use")
	s, err = promote(ctx, env, s)
	if step.Done(err) != nil {
		return fmt.Errorf("Vault takes the new unseal keys, but the Secret still lists the old ones as in use: "+
			"run ohmlab rotate --resume before any Vault pod restarts: %w", err)
	}

	step = env.UI.Step("Check that Vault takes the stored keys")
	ok, err := takes(ctx, c, s, "")
	if err == nil && !ok {
		err = errors.New("Vault refused them: do not restart it")
	}
	if step.Done(err) != nil {
		return err
	}
	return env.UI.Step("Rotate the encryption key").Done(c.RotateEncryptionKey(ctx))
}

// rekey has Vault make new keys, stages them, and has Vault switch to them.
func rekey(ctx context.Context, env Env, c *vault.Client, s *corev1.Secret) (*corev1.Secret, error) {
	seal, err := readyToRekey(ctx, c, s)
	if err != nil {
		return nil, err
	}
	made, err := c.StartRekey(ctx, shares(s, ""), seal.Shares, seal.Threshold)
	if err != nil {
		return nil, err
	}
	for i, k := range made.Keys {
		s.Data[nextPrefix+unsealPrefix+strconv.Itoa(i)] = []byte(k)
	}
	staged, err := update(ctx, env, s)
	if err != nil {
		ctx, stop := afterwards(ctx)
		defer stop()
		return nil, errors.Join(err, c.CancelRekey(ctx))
	}
	if err := c.VerifyRekey(ctx, made); err != nil {
		return nil, fmt.Errorf("Vault may have switched to the new unseal keys: "+
			"run ohmlab rotate --resume before any Vault pod restarts: %w", err)
	}
	return staged, nil
}

// settle ends a run that stopped with keys staged. It reports whether Vault
// already takes them; otherwise it drops them.
func settle(ctx context.Context, env Env, c *vault.Client, s *corev1.Secret) (*corev1.Secret, bool, error) {
	if err := c.CancelRekey(ctx); err != nil {
		return nil, false, err
	}
	if ok, err := takes(ctx, c, s, nextPrefix); err != nil || ok {
		return s, ok, err
	}
	ok, err := takes(ctx, c, s, "")
	if err != nil {
		return nil, false, err
	}
	if !ok {
		return nil, false, fmt.Errorf("Vault takes neither the unseal keys in use nor the staged ones of Secret %s/%s: "+
			"do not restart it, it could not be unsealed", vaultNamespace, unsealName)
	}
	for k := range s.Data {
		if strings.HasPrefix(k, nextPrefix+unsealPrefix) {
			delete(s.Data, k)
		}
	}
	s, err = update(ctx, env, s)
	return s, false, err
}

// HalfDone reports whether a rotation of the unseal keys stopped with keys
// staged.
func HalfDone(ctx context.Context, env Env) (bool, error) {
	s, err := unsealSecret(ctx, env)
	if err != nil {
		return false, err
	}
	return len(shares(s, nextPrefix)) > 0, nil
}

// promote puts the staged keys in use, keeps the ones they replace for the
// backups made with them, and drops the sets no backup needs any more.
func promote(ctx context.Context, env Env, s *corev1.Secret) (*corev1.Secret, error) {
	now := env.Now()
	next := map[string][]byte{}
	for k, v := range s.Data {
		switch bare, staged := strings.CutPrefix(k, nextPrefix); {
		case staged && strings.HasPrefix(bare, unsealPrefix):
			next[bare] = v
		case strings.HasPrefix(k, unsealPrefix):
			next[breakglass.PreviousPrefix(now)+k] = v
		case !breakglass.Expired(k, now):
			next[k] = v
		}
	}
	s.Data = next
	return update(ctx, env, s)
}

// takes reports whether Vault takes the unseal keys stored under prefix. The
// root token made to find out is revoked at once.
func takes(ctx context.Context, c *vault.Client, s *corev1.Secret, prefix string) (bool, error) {
	_, accessor, err := newRoot(ctx, c, shares(s, prefix))
	c.UseToken(string(s.Data[rootKey]))
	if errors.Is(err, vault.ErrShareRefused) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	ctx, stop := afterwards(ctx)
	defer stop()
	return true, c.RevokeAccessor(ctx, accessor)
}
