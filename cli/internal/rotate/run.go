// Package rotate replaces a cluster's secrets after a leak, one item at a
// time. Every item can be run again after a stop, and none of them prints a
// value.
package rotate

import (
	"context"
	"fmt"
	"slices"
	"strings"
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
	// Nodes reaches the machines, which the cluster's API does not.
	Nodes Nodes
	// Agents reaches the remote clusters, which this one's API does not.
	Agents AgentAccess
	UI     *ui.UI
	Now    func() time.Time
}

// Item is one secret, or one set of them, replaced together.
type Item struct {
	Name, Summary string
	// OutsideBundle is set when nothing it replaces is in the break-glass bundle.
	OutsideBundle bool
	// Describe returns the steps Run would take here. It changes nothing.
	Describe func(ctx context.Context, env Env) ([]string, error)
	// Run replaces the secret. It is safe to run again after a stop.
	Run func(ctx context.Context, env Env) error
}

func namesOf(items []Item) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.Name)
	}
	return out
}

// Plan prints what a run would do.
func Plan(ctx context.Context, env Env, items []Item) error {
	for i, it := range items {
		steps, err := it.Describe(ctx, env)
		if err != nil {
			err = fmt.Errorf("%s: %w", it.Name, err)
			if others := slices.Delete(slices.Clone(items), i, i+1); len(others) > 0 {
				err = fmt.Errorf("%w\nTo do the others first: ohmlab rotate %s", err, strings.Join(namesOf(others), " "))
			}
			return err
		}
		env.UI.Info("%s: %s", it.Name, it.Summary)
		for _, s := range steps {
			env.UI.Info("  - %s", s)
		}
	}
	return nil
}

// Run replaces the items j does not list as done, in order, and stops at the
// first failure. The journal at path follows the run, and stays: a run is over
// once the bundle is written, which is the caller's to do.
func Run(ctx context.Context, env Env, items []Item, j *Journal, path string) error {
	if err := j.Save(path); err != nil {
		return err
	}
	env.Agents.done = func(cluster string) error {
		j.Clusters = slices.DeleteFunc(j.Clusters, func(name string) bool { return name == cluster })
		return j.Save(path)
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
		if it.Name == agentCertificates && len(j.Clusters) > 0 {
			continue // an earlier run was asked for more clusters than this one
		}
		j.Done = append(j.Done, it.Name)
		if err := j.Save(path); err != nil {
			return err
		}
	}
	return nil
}
