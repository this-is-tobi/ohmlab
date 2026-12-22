package rotate

import (
	"context"
	"errors"
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"

	"github.com/this-is-tobi/ohmlab/cli/internal/vault"
)

// replacedAccessor names, on the Secret, the root token the stored one
// replaced. A run stopped before revoking it is finished by the next.
const replacedAccessor = "ohmlab.fr/replaced-root-accessor"

// VaultRoot replaces Vault's root token.
func VaultRoot() Item {
	return Item{
		Name:    "vault-root",
		Summary: "a new root token for Vault, the old one revoked",
		Describe: func(ctx context.Context, env Env) ([]string, error) {
			_, _, stop, err := vaultAsRoot(ctx, env)
			if err != nil {
				return nil, err
			}
			stop()
			return []string{
				"make a root token with the stored unseal keys",
				fmt.Sprintf("store it as %s in Secret %s/%s", rootKey, vaultNamespace, unsealName),
				"revoke the old one, and every token made with it",
				"list the other root tokens, without touching them",
			}, nil
		},
		Run: rotateVaultRoot,
	}
}

// vaultAsRoot reads the Secret and connects to Vault with its root token.
func vaultAsRoot(ctx context.Context, env Env) (*corev1.Secret, *vault.Client, func(), error) {
	s, err := unsealSecret(ctx, env)
	if err != nil {
		return nil, nil, nil, err
	}
	c, stop, err := env.Vault(ctx, string(s.Data[rootKey]))
	if err != nil {
		return nil, nil, nil, err
	}
	if self, err := c.LookupSelf(ctx); err != nil || !self.Root() {
		stop()
		if err == nil || errors.Is(err, vault.ErrForbidden) {
			err = errors.New("Vault does not take it as a root token")
		}
		return nil, nil, nil, fmt.Errorf("the %s stored in Secret %s/%s: %w", rootKey, vaultNamespace, unsealName, err)
	}
	return s, c, stop, nil
}

func rotateVaultRoot(ctx context.Context, env Env) error {
	s, c, stop, err := vaultAsRoot(ctx, env)
	if err != nil {
		return err
	}
	defer stop()
	old := string(s.Data[rootKey])
	self, err := c.LookupSelf(ctx)
	if err != nil {
		return err
	}
	if err := revokeLeftover(ctx, env, c, s.Annotations[replacedAccessor]); err != nil {
		return err
	}

	step := env.UI.Step("Make a new root token")
	token, accessor, err := newRoot(ctx, c, shares(s, ""))
	if step.Done(err) != nil {
		return err
	}

	step = env.UI.Step("Store it")
	s.Data[rootKey] = []byte(token)
	if s.Annotations == nil {
		s.Annotations = map[string]string{}
	}
	s.Annotations[replacedAccessor] = self.Accessor
	_, err = update(ctx, env, s)
	if step.Done(err) != nil {
		if errors.Is(err, errUnknown) {
			return fmt.Errorf("both root tokens still work, run it again: %w", err)
		}
		// Nobody holds the new token now.
		ctx, stop := afterwards(ctx)
		defer stop()
		c.UseToken(old)
		return errors.Join(err, c.RevokeAccessor(ctx, accessor))
	}

	step = env.UI.Step("Revoke the old root token")
	c.UseToken(old)
	revokeErr := c.RevokeSelf(ctx)
	if _, err = c.LookupSelf(ctx); errors.Is(err, vault.ErrForbidden) {
		err = nil
	} else {
		err = fmt.Errorf("the new root token is stored, but the old one still works: %w", errors.Join(revokeErr, err))
	}
	if step.Done(err) != nil {
		return err
	}

	c.UseToken(token)
	others, err := c.OtherRootTokens(ctx)
	if err != nil {
		return err
	}
	for _, o := range others {
		env.UI.Warn("another root token works: %q, made %s. If nobody knows it, revoke it: vault token revoke -accessor %s",
			o.DisplayName, o.Created.Format(time.RFC3339), o.Accessor)
	}
	return nil
}

// newRoot makes a root token, leaves c holding it, and returns it with its
// accessor.
func newRoot(ctx context.Context, c *vault.Client, keys []string) (token, accessor string, err error) {
	token, err = c.GenerateRoot(ctx, keys)
	if err != nil {
		return "", "", err
	}
	c.UseToken(token)
	self, err := c.LookupSelf(ctx)
	if err == nil && !self.Root() {
		err = errors.New("the token Vault made is not a root token")
	}
	if err != nil {
		ctx, stop := afterwards(ctx)
		defer stop()
		return "", "", errors.Join(err, c.RevokeSelf(ctx))
	}
	return token, self.Accessor, nil
}

// revokeLeftover revokes the root token of that accessor, if it still works.
func revokeLeftover(ctx context.Context, env Env, c *vault.Client, accessor string) error {
	if accessor == "" {
		return nil
	}
	others, err := c.OtherRootTokens(ctx)
	if err != nil {
		return err
	}
	for _, o := range others {
		if o.Accessor == accessor {
			return env.UI.Step("Revoke the root token an earlier run left").Done(c.RevokeAccessor(ctx, accessor))
		}
	}
	return nil
}

// afterwards is for what must be undone even when the command is stopped.
func afterwards(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
}
