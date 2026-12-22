// Package rotate replaces a cluster's secrets after a leak, one item at a
// time. Every item can be run again after a stop, and none of them prints a
// value.
package rotate

import (
	"context"
	"fmt"
	"os"
	"slices"
	"time"

	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"

	"github.com/this-is-tobi/ohmlab/cli/internal/ui"
	"github.com/this-is-tobi/ohmlab/cli/internal/vault"
)

// Env is what the items work with.
type Env struct {
	Kube    kubernetes.Interface
	Dynamic dynamic.Interface
	// Vault connects to the cluster's Vault with a token; the returned func
	// ends the connection.
	Vault func(ctx context.Context, token string) (*vault.Client, func(), error)
	UI    *ui.UI
	Now   func() time.Time
}

// Item is one secret, or one set of them, replaced together.
type Item struct {
	Name, Summary string
	// Describe returns the steps Run would take here. It changes nothing.
	Describe func(ctx context.Context, env Env) ([]string, error)
	// Run replaces the secret. It is safe to run again after a stop.
	Run func(ctx context.Context, env Env) error
}

// Plan prints what a run would do.
func Plan(ctx context.Context, env Env, items []Item) error {
	for _, it := range items {
		steps, err := it.Describe(ctx, env)
		if err != nil {
			return fmt.Errorf("%s: %w", it.Name, err)
		}
		env.UI.Info("%s: %s", it.Name, it.Summary)
		for _, s := range steps {
			env.UI.Info("  - %s", s)
		}
	}
	return nil
}

// Run replaces the items j does not list as done, in order, and stops at the
// first failure. The journal at path follows the run, and goes when nothing it
// was asked for is left.
func Run(ctx context.Context, env Env, items []Item, j *Journal, path string) error {
	if err := j.Save(path); err != nil {
		return err
	}
	for _, it := range items {
		if slices.Contains(j.Done, it.Name) {
			continue
		}
		// An item ends what it began: stopping is between two of them.
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("stopped before %s: %w", it.Name, err)
		}
		env.UI.Info("%s: %s", it.Name, it.Summary)
		if err := it.Run(ctx, env); err != nil {
			return fmt.Errorf("%s: %w", it.Name, err)
		}
		j.Done = append(j.Done, it.Name)
		if err := j.Save(path); err != nil {
			return err
		}
	}
	if len(j.Left()) > 0 {
		return nil
	}
	return os.Remove(path)
}
