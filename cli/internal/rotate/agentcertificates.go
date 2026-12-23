package rotate

import (
	"cmp"
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"

	"github.com/this-is-tobi/ohmlab/cli/internal/agents"
	"github.com/this-is-tobi/ohmlab/cli/internal/vault"
)

const agentCertificates = "agent-certificates"

// AgentAccess is how to reach the remote clusters of a hub.
type AgentAccess struct {
	// Clusters are the ones to do, every one the hub declares when empty.
	Clusters []string
	// Contexts are their kubeconfig contexts, as <cluster>=<context>, or the
	// context alone when there is one cluster to do.
	Contexts []string
	// BlockOnly cuts off the clusters that have no context.
	BlockOnly bool
	// Timeout is how long a certificate may take to come, and then an agent to
	// be back.
	Timeout time.Duration
	// Steady is how long an agent has to stay connected afterwards: longer than
	// its probe takes to see that it is not.
	Steady time.Duration
	// Connect reaches the cluster of a kubeconfig context.
	Connect func(ctx context.Context, name string) (kubernetes.Interface, dynamic.Interface, error)

	// done records a cluster as soon as it is.
	done func(cluster string) error
}

// AgentCertificates replaces the certificates the remote clusters' agents call
// the hub with.
func AgentCertificates() Item {
	return Item{
		Name:          agentCertificates,
		Summary:       "new certificates for the agents of the remote clusters, every other one refused",
		OutsideBundle: true,
		Describe: func(ctx context.Context, env Env) ([]string, error) {
			targets, err := agentTargets(ctx, env)
			if err != nil {
				return nil, err
			}
			if len(targets) == 0 {
				return []string{"nothing: no remote cluster goes through an agent"}, nil
			}
			_, stop, err := Root(ctx, env)
			if err != nil {
				return nil, err
			}
			stop()
			var steps []string
			for _, t := range targets {
				if t.remote == nil {
					steps = append(steps, fmt.Sprintf("%s: refuse every certificate of its agent, which is cut off until ohmlab cluster add %s", t.Name, t.Name))
					continue
				}
				steps = append(steps, fmt.Sprintf("%s (context %s): renew the agent's certificate and the hub's, refuse every other one Vault issued to it, and wait for the agent", t.Name, t.context))
			}
			return append(steps, "the hub: another key to sign the agents' logins with, which ends the ones made before. Its principal restarts, and every agent is back within a minute or two"), nil
		},
		Run: func(ctx context.Context, env Env) error {
			targets, err := agentTargets(ctx, env)
			if err != nil {
				return err
			}
			// One cluster that is away must not hold back the others.
			var failed error
			var replaced []agentTarget
			for _, t := range targets {
				if err := ctx.Err(); err != nil {
					return errors.Join(failed, fmt.Errorf("stopped before %s: %w", t.Name, err))
				}
				if err := t.replace(ctx, env); err != nil {
					failed = errors.Join(failed, fmt.Errorf("%s: %w", t.Name, err))
					continue
				}
				replaced = append(replaced, t)
			}
			if len(replaced) == 0 {
				return failed
			}
			if err := endSessions(ctx, env, replaced[0].Namespace); err != nil {
				return errors.Join(failed, err)
			}
			for _, t := range replaced {
				err := t.back(ctx, env)
				if err == nil && env.Agents.done != nil {
					err = env.Agents.done(t.Name)
				}
				if err != nil {
					failed = errors.Join(failed, fmt.Errorf("%s: %w", t.Name, err))
				}
			}
			return failed
		},
	}
}

// agentTarget is a cluster to do. Without a remote it is only cut off.
type agentTarget struct {
	agents.Cluster
	context string
	remote  *agents.Remote
}

// agentTargets works out the clusters to do, and checks that each context is
// the cluster it is given for.
func agentTargets(ctx context.Context, env Env) ([]agentTarget, error) {
	declared, err := agents.Declared(ctx, env.Dynamic)
	if err != nil {
		return nil, err
	}
	names, err := AgentClusters(declared, env.Agents.Clusters)
	if err != nil {
		return nil, err
	}
	contexts, err := contextsOf(names, env.Agents.Contexts)
	if err != nil {
		return nil, err
	}
	var targets []agentTarget
	var missing []string
	for _, c := range declared {
		if !slices.Contains(names, c.Name) {
			continue
		}
		t := agentTarget{Cluster: c, context: contexts[c.Name]}
		if t.context == "" && !env.Agents.BlockOnly {
			missing = append(missing, c.Name)
		}
		targets = append(targets, t)
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("a new certificate is made on the cluster itself: give the kubeconfig context of %s with --cluster-context <cluster>=<context>, "+
			"or pass --block-only to cut off from here the clusters without one", strings.Join(missing, ", "))
	}
	for i, t := range targets {
		if t.context == "" {
			continue
		}
		kube, dyn, err := env.Agents.Connect(ctx, t.context)
		if err != nil {
			return nil, fmt.Errorf("--cluster-context: %w", err)
		}
		remote, name, err := agents.Find(ctx, kube, dyn)
		if err != nil {
			return nil, fmt.Errorf("the cluster of context %s: %w", t.context, err)
		}
		if name != t.Name {
			return nil, fmt.Errorf("the cluster of context %s is %s, not %s: its agent has that name", t.context, name, t.Name)
		}
		if err := t.ours(ctx, env, remote); err != nil {
			return nil, err
		}
		targets[i].remote = &remote
	}
	return targets, nil
}

// ours checks that the agent is this hub's: another hub can have a cluster of
// the same name.
func (t agentTarget) ours(ctx context.Context, env Env, remote agents.Remote) error {
	// Before the list, which then has it whatever is renewed meanwhile.
	serial, err := remote.Serial(ctx)
	if err != nil {
		return err
	}
	c, stop, err := Root(ctx, env)
	if err != nil {
		return err
	}
	defer stop()
	certs, err := c.IssuedCertificates(ctx, t.Mount)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(certs, func(cert *x509.Certificate) bool { return vault.SerialNumber(cert) == serial }) {
		return fmt.Errorf("the certificate of the agent of context %s does not come from this hub's Vault: is it the %s of another hub? If it is this hub's, repair it first: ohmlab cluster add %s", t.context, t.Name, t.Name)
	}
	return nil
}

// AgentClusters returns the names wanted among the clusters the hub declares,
// all of them when none is.
func AgentClusters(declared []agents.Cluster, wanted []string) ([]string, error) {
	var known, out []string
	for _, c := range declared {
		known = append(known, c.Name)
		if len(wanted) == 0 || slices.Contains(wanted, c.Name) {
			out = append(out, c.Name)
		}
	}
	for _, name := range wanted {
		if !slices.Contains(known, name) {
			return nil, fmt.Errorf("the hub declares no cluster %q that goes through an agent (it declares: %s)", name, cmp.Or(strings.Join(known, ", "), "none"))
		}
	}
	return out, nil
}

// contextsOf reads the contexts given for clusters.
func contextsOf(clusters, given []string) (map[string]string, error) {
	out := map[string]string{}
	for _, g := range given {
		cluster, name, named := strings.Cut(g, "=")
		if !named {
			if len(clusters) != 1 {
				return nil, fmt.Errorf("--cluster-context %s: say whose it is, as <cluster>=<context> (clusters: %s)", g, cmp.Or(strings.Join(clusters, ", "), "none"))
			}
			cluster, name = clusters[0], g
		}
		switch {
		case name == "":
			return nil, fmt.Errorf("--cluster-context %s names no context", g)
		case !slices.Contains(clusters, cluster):
			return nil, fmt.Errorf("--cluster-context %s: %s is not one of the clusters to do (%s)", g, cluster, cmp.Or(strings.Join(clusters, ", "), "none"))
		case out[cluster] != "":
			return nil, fmt.Errorf("--cluster-context names two contexts for %s", cluster)
		}
		out[cluster] = name
	}
	return out, nil
}

// endSessions ends the logins made before. It interrupts every agent, so it
// comes once per run.
func endSessions(ctx context.Context, env Env, namespace string) error {
	step := env.UI.Step("End the logins made before")
	ctx, stop := context.WithTimeout(ctx, env.Agents.Timeout)
	defer stop()
	if err := step.Done(agents.EndSessions(ctx, env.Kube, env.Dynamic, namespace, env.Now())); err != nil {
		return fmt.Errorf("the old certificates are refused, but whoever logged in with one may still be in: %w", err)
	}
	return nil
}

// replace gives the cluster new certificates and has the hub refuse the others.
func (t agentTarget) replace(ctx context.Context, env Env) error {
	if t.remote == nil {
		if err := t.block(ctx, env); err != nil {
			return err
		}
		env.UI.Warn("%s is cut off, but can still ask the hub's Vault for a certificate, and does before the old one runs out. To end that too: ohmlab cluster remove %s", t.Name, t.Name)
		return nil
	}
	step := env.UI.Step("Renew the certificates of " + t.Name)
	agent, err := t.renew(ctx, env, t.remote.Dynamic, t.remote.Namespace, agents.ClientSecret)
	var hub string
	state := "The certificates in use were not replaced, and still work"
	if err == nil {
		hub, err = t.renew(ctx, env, env.Dynamic, t.Namespace, t.Secret)
		state = "The agent has a new certificate, the hub does not, and the old ones still work"
	}
	if step.Done(err) != nil {
		return fmt.Errorf("%w\n%s. To cut the cluster off meanwhile: ohmlab rotate %s --cluster %s --block-only", err, state, agentCertificates, t.Name)
	}
	return t.block(ctx, env, agent, hub)
}

// back waits for the agent of a cluster that was given a new certificate.
func (t agentTarget) back(ctx context.Context, env Env) error {
	if t.remote == nil {
		return nil
	}
	step := env.UI.Step("Wait for the agent of " + t.Name)
	ctx, stop := context.WithTimeout(ctx, env.Agents.Timeout+env.Agents.Steady)
	defer stop()
	if err := step.Done(t.remote.StaysConnected(ctx, env.Agents.Steady)); err != nil {
		return fmt.Errorf("its certificates are replaced, but its agent is not back: %w\nTo repair it: ohmlab cluster add %s", err, t.Name)
	}
	return nil
}

func (t agentTarget) renew(ctx context.Context, env Env, dyn dynamic.Interface, namespace, name string) (string, error) {
	ctx, stop := context.WithTimeout(ctx, env.Agents.Timeout)
	defer stop()
	return agents.Renew(ctx, dyn, namespace, name, env.Now())
}

// block makes the principal refuse every certificate Vault issued to the
// cluster but those kept and those in use. Vault's own list also has the ones
// nobody saw.
func (t agentTarget) block(ctx context.Context, env Env, kept ...string) error {
	step := env.UI.Step("Refuse the other certificates of " + t.Name)
	c, stop, err := Root(ctx, env)
	if err != nil {
		return step.Done(err)
	}
	defer stop()
	certs, err := c.IssuedCertificates(ctx, t.Mount)
	if err != nil {
		return step.Done(err)
	}
	// VSO renews by itself too: what it got meanwhile is in the list.
	hub, err := agents.Serial(ctx, env.Dynamic, t.Namespace, t.Secret)
	if err != nil {
		return step.Done(err)
	}
	kept = append(kept, hub)
	if t.remote != nil {
		agent, err := t.remote.Serial(ctx)
		if err != nil {
			return step.Done(err)
		}
		kept = append(kept, agent)
	}
	others := slices.DeleteFunc(agents.IssuedTo(certs, t.Name, env.Now()), func(cert *x509.Certificate) bool {
		return slices.Contains(kept, vault.SerialNumber(cert))
	})
	return step.Done(agents.Block(ctx, env.Kube, t.Namespace, t.Name, others))
}
