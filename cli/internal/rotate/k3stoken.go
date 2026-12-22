package rotate

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/this-is-tobi/ohmlab/cli/internal/breakglass"
)

const k3sToken = "k3s-token"

// Nodes runs the play that replaces the k3s token: it lives in files on every
// node, and the servers restart to take a new one.
type Nodes struct {
	// TokenFile is where the play keeps the token in use on this computer.
	TokenFile string
	// Play is what Rotate runs, for the plan.
	Play string
	// Check says why the play cannot run; nil when it can.
	Check func() error
	// Rotate runs it. A run that stopped is finished by another one.
	Rotate func(ctx context.Context) error
}

// K3sToken replaces the token servers and agents join the cluster with, which
// also encrypts the cluster's keys in etcd.
func K3sToken() Item {
	return Item{
		Name:     k3sToken,
		Summary:  "a new token for k3s nodes to join with, then a restart of k3s on each",
		Describe: describeK3sToken,
		Run:      rotateK3sToken,
	}
}

func describeK3sToken(ctx context.Context, env Env) ([]string, error) {
	k3s, err := RunsK3s(ctx, env)
	if err != nil {
		return nil, err
	}
	if !k3s {
		return []string{"nothing: no node of this cluster runs k3s"}, nil
	}
	if _, err := playable(ctx, env); err != nil {
		return nil, err
	}
	return []string{
		"make a new token and give it to every node, after a snapshot of etcd: " + env.Nodes.Play,
		"in the same play, restart k3s on the nodes one at a time, servers first: pods keep running",
	}, nil
}

func rotateK3sToken(ctx context.Context, env Env) error {
	k3s, err := RunsK3s(ctx, env)
	if err != nil {
		return err
	}
	if !k3s {
		env.UI.Info("Nothing to do: no node of this cluster runs k3s.")
		return nil
	}
	before, err := playable(ctx, env)
	if err != nil {
		return err
	}
	if err := env.UI.Step("Give every node a new token, and restart k3s on each").Done(env.Nodes.Rotate(ctx)); err != nil {
		return err
	}
	after, err := tokenInUse(ctx, env)
	if err != nil {
		return err
	}
	if after == before {
		env.UI.Info("The token is the one an earlier run made: this one finished giving it to the nodes.")
	}
	return nil
}

// RunsK3s reports whether a node of the cluster is one of k3s.
func RunsK3s(ctx context.Context, env Env) (bool, error) {
	nodes, err := env.Kube.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return false, fmt.Errorf("list the nodes: %w", err)
	}
	return slices.ContainsFunc(nodes.Items, func(n corev1.Node) bool {
		return strings.Contains(n.Status.NodeInfo.KubeletVersion, "+k3s")
	}), nil
}

// playable returns the token in use, once sure that the play can run and that
// its inventory is this cluster's.
func playable(ctx context.Context, env Env) (string, error) {
	if err := env.Nodes.Check(); err != nil {
		return "", err
	}
	return tokenInUse(ctx, env)
}

func tokenInUse(ctx context.Context, env Env) (string, error) {
	raw, err := os.ReadFile(env.Nodes.TokenFile)
	token := strings.TrimSpace(string(raw))
	if err == nil && token == "" {
		err = fmt.Errorf("%s is empty", env.Nodes.TokenFile)
	}
	if err != nil {
		return "", fmt.Errorf("the token in use: %w: ohmlab provision --tags k3s-masters fetches it", err)
	}
	if err := breakglass.CheckToken(ctx, env.Kube, token); err != nil {
		return "", fmt.Errorf("the token in %s: %w: name this cluster's inventory with --inventory", env.Nodes.TokenFile, err)
	}
	return token, nil
}
