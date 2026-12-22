package rotate

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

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
	} else if _, err := fullRecord(ctx, c, s); err != nil {
		return nil, err
	}
	return append(steps,
		"make new unseal keys with the stored ones",
		fmt.Sprintf("store them in Secret %s/%s before Vault switches to them", vaultNamespace, unsealName),
		fmt.Sprintf("keep the old ones there for %d days, for the snapshots taken with them", int(breakglass.KeepUnsealKeys.Hours()/24)),
		"rotate the key Vault encrypts new data with",
	), nil
}

// fullRecord checks that the Secret holds as many unseal keys as Vault has.
func fullRecord(ctx context.Context, c *vault.Client, s *corev1.Secret) (vault.SealStatus, error) {
	seal, err := c.SealStatus(ctx)
	if n := len(shares(s, "")); err == nil && n != seal.Shares {
		err = fmt.Errorf("Secret %s/%s holds %d unseal keys, but Vault has %d", vaultNamespace, unsealName, n, seal.Shares)
	}
	return seal, err
}

func rotateUnsealKeys(ctx context.Context, env Env) error {
	s, c, stop, err := vaultAsRoot(ctx, env)
	if err != nil {
		return err
	}
	defer stop()
	if err := clearRootAttempt(ctx, env, c); err != nil {
		return err
	}

	live := false
	if len(shares(s, nextPrefix)) > 0 {
		step := env.UI.Step("Finish the run that stopped")
		s, live, err = settle(ctx, env, c, s)
		if step.Done(err) != nil {
			return err
		}
	}
	var made vault.Rekey
	if !live {
		if err := clearRekey(ctx, env, c); err != nil {
			return err
		}
		step := env.UI.Step("Make new unseal keys")
		s, made, err = stage(ctx, env, c, s)
		if step.Done(err) != nil {
			return err
		}
	}

	// Until Vault and the Secret agree again, no Vault pod that restarts can
	// be unsealed: being stopped has to wait for the end.
	ctx, done := unstoppable(ctx, 2*time.Minute)
	defer done()
	if !live {
		if err := env.UI.Step("Have Vault switch to them").Done(c.VerifyRekey(ctx, made)); err != nil {
			return fmt.Errorf("Vault may have switched to the new unseal keys: "+
				"run ohmlab rotate --resume before any Vault pod restarts: %w", err)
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
	if err := env.UI.Step("Rotate the encryption key").Done(c.RotateEncryptionKey(ctx)); err != nil {
		return err
	}
	env.UI.Info("The snapshots taken before now still open with the replaced keys: whoever holds both can read them.")
	return nil
}

// clearRekey makes room for a rekey, as clearRootAttempt does for a root token.
func clearRekey(ctx context.Context, env Env, c *vault.Client) error {
	running, err := c.RekeyRunning(ctx)
	if err != nil || !running {
		return err
	}
	return cancelAttempt(ctx, env, "replace the unseal keys", c.CancelRekey)
}

// stage has Vault make new keys and stores them beside the ones in use. Vault
// waits to be given them back before it switches.
func stage(ctx context.Context, env Env, c *vault.Client, s *corev1.Secret) (*corev1.Secret, vault.Rekey, error) {
	seal, err := fullRecord(ctx, c, s)
	if err != nil {
		return nil, vault.Rekey{}, err
	}
	made, err := c.StartRekey(ctx, shares(s, ""), seal.Shares, seal.Threshold)
	if err != nil {
		return nil, vault.Rekey{}, err
	}
	staged, err := update(ctx, env, s, func(s *corev1.Secret) {
		for i, k := range made.Keys {
			s.Data[nextPrefix+unsealPrefix+strconv.Itoa(i)] = []byte(k)
		}
	})
	if err != nil {
		ctx, stop := unstoppable(ctx, 30*time.Second)
		defer stop()
		return nil, vault.Rekey{}, errors.Join(err, c.CancelRekey(ctx))
	}
	return staged, made, nil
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
	s, err = update(ctx, env, s, func(s *corev1.Secret) {
		for k := range s.Data {
			if strings.HasPrefix(k, nextPrefix+unsealPrefix) {
				delete(s.Data, k)
			}
		}
	})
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
	return update(ctx, env, s, func(s *corev1.Secret) {
		data := map[string][]byte{}
		for k, v := range s.Data {
			switch bare, staged := strings.CutPrefix(k, nextPrefix); {
			case staged && strings.HasPrefix(bare, unsealPrefix):
				data[bare] = v
			case strings.HasPrefix(k, unsealPrefix):
				data[breakglass.PreviousPrefix(now)+k] = v
			case !breakglass.Expired(k, now):
				data[k] = v
			}
		}
		s.Data = data
	})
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
	ctx, stop := unstoppable(ctx, 30*time.Second)
	defer stop()
	return true, c.RevokeAccessor(ctx, accessor)
}
