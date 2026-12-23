// Package cluster is `ohmlab cluster`.
package cluster

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"regexp"
	"slices"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	"github.com/this-is-tobi/ohmlab/cli/internal/agents"
	"github.com/this-is-tobi/ohmlab/cli/internal/bootstrap"
	"github.com/this-is-tobi/ohmlab/cli/internal/breakglass"
	"github.com/this-is-tobi/ohmlab/cli/internal/config"
	"github.com/this-is-tobi/ohmlab/cli/internal/kubeclient"
	"github.com/this-is-tobi/ohmlab/cli/internal/runner"
	"github.com/this-is-tobi/ohmlab/cli/internal/tlsaudit"
	"github.com/this-is-tobi/ohmlab/cli/internal/ui"
	"github.com/this-is-tobi/ohmlab/cli/internal/vault"
	"github.com/this-is-tobi/ohmlab/cli/internal/vaultconn"
)

// Cmd is `ohmlab cluster`.
var Cmd = &cobra.Command{
	Use:   "cluster",
	Short: "Add the remote clusters the hub deploys to",
	Long: `A remote cluster runs an agent (argocd-agent) that calls the hub's Argo CD with a
certificate of its own: the hub holds no credential of the cluster, and needs no
route to it.`,
}

type options struct {
	workspace                                 config.Flags
	kubeconfig, clusterContext, chart, values string
	timeout                                   time.Duration
	dryRun, yes                               bool
}

var addFlags options

var addCmd = &cobra.Command{
	Use:   "add <name> --cluster-context <context>",
	Short: "Install a cluster's agent, or repair it",
	Long: `Make a cluster one the hub deploys to through an agent.

It first compares the instances repository with the cluster. While something is
missing there, it prints what to commit, the cluster's public keys filled in,
and stops: commit it, let the hub sync, run it again. It edits no file.

It then checks that the cluster reaches the hub, gets a certificate of one day
from the hub's Vault with the cluster's own login, installs the agent with helm
(Helm 4), and waits: for the agent, for the Applications the hub sends, and for
the certificate the cluster renews by itself from then on.

Run it again to repair a cluster: an agent that works is left as it is, and one
that lost its certificate, or was built again, gets a new one.

The hub is the workspace's context, as for ohmlab bootstrap (--context,
$KUBE_CONTEXT_NAME, contextName in ohmlab.yaml, else ohmlab), and the cluster is
--cluster-context: neither is ever whichever one is current.`,
	Example: `  ohmlab cluster add nonprod --cluster-context nonprod --dry-run
  ohmlab cluster add nonprod --cluster-context nonprod`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		// An interrupt ends the run between two calls, so that the check's pod
		// is removed and helm records where it stopped.
		ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		noColor, _ := cmd.Flags().GetBool("no-color")
		return add(ctx, newUI(noColor, addFlags.yes), args[0], addFlags)
	},
}

func init() {
	f := addCmd.Flags()
	config.AddFlags(f, &addFlags.workspace)
	for _, name := range []string{"inventory", "vault-password-file"} {
		_ = f.MarkHidden(name) // no Ansible runs
	}
	f.Lookup("instance").Usage = "the hub's instance (default: instance in " + config.DefaultPath + ", else the only one that runs the ohmlab app)"
	f.StringVar(&addFlags.workspace.ContextName, "context", "", "the hub's kubeconfig context (default: $KUBE_CONTEXT_NAME, contextName in "+config.DefaultPath+", else ohmlab)")
	f.StringVar(&addFlags.clusterContext, "cluster-context", "", "the cluster's kubeconfig context (required)")
	f.StringVar(&addFlags.kubeconfig, "kubeconfig", "", "path to kubeconfig (default: $KUBECONFIG, then ~/.kube/config)")
	f.StringVar(&addFlags.chart, "chart", "", "a chart directory to install instead of the one the instance's argocd-agent entry names")
	f.StringVar(&addFlags.values, "values", "", "the agent's values file, for an instance that keeps its values in another repository")
	f.DurationVar(&addFlags.timeout, "timeout", 15*time.Minute, "how long to wait for the hub, for its Vault, and for what the hub sends")
	f.BoolVar(&addFlags.dryRun, "dry-run", false, "check and print what would be done, and change no cluster")
	f.BoolVarP(&addFlags.yes, "yes", "y", false, "install without asking")
	Cmd.AddCommand(addCmd)
}

func newUI(noColor, yes bool) *ui.UI {
	mode, color := ui.Detect(os.Stdout, noColor)
	return ui.New(ui.Options{Mode: mode, Color: color, Yes: yes})
}

func add(ctx context.Context, u *ui.UI, name string, o options) error {
	if err := checkName(name); err != nil {
		return err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	s, _, err := config.Resolve(cwd, o.workspace, os.Getenv)
	if err != nil {
		return err
	}
	repository, err := agents.ReadRepository(s.Instances, s.Instance, name)
	if err != nil {
		return err
	}
	c, err := connect(o, s)
	if err != nil {
		return err
	}
	return agents.Add{
		Cluster: name, Hub: c.hub, Remote: c.remote, Repository: repository, ChartDir: o.chart, Product: s.Product, Values: o.values,
		Helm: bootstrap.Kube{Kubeconfig: o.kubeconfig, Context: o.clusterContext}, Runner: runner.Exec{}, UI: u,
		Vault: func(ctx context.Context) (*vault.Client, func(), error) {
			return vaultconn.Open(ctx, c.hub.Kube, c.forward, breakglass.VaultNamespace, "")
		},
		Keys: func(ctx context.Context) (agents.Keys, error) {
			return agents.ReadKeys(ctx, func(ctx context.Context, path string) ([]byte, error) {
				return c.remote.Kube.Discovery().RESTClient().Get().AbsPath(path).DoRaw(ctx)
			}, agents.Published)
		},
		Timeout: o.timeout, DryRun: o.dryRun, Now: time.Now,
	}.Run(ctx)
}

// ends are the two clusters, and the way to the hub's Vault.
type ends struct {
	hub, remote agents.End
	forward     tlsaudit.ForwardFunc
}

func connect(o options, s config.Settings) (ends, error) {
	if o.clusterContext == "" {
		return ends{}, errors.New("which cluster? name its kubeconfig context with --cluster-context")
	}
	hubConfig, err := kubeclient.Named(o.kubeconfig, s.ContextName)
	if err != nil {
		return ends{}, fmt.Errorf("the hub: %w: set contextName in %s, or pass --context", err, config.DefaultPath)
	}
	remoteConfig, err := kubeclient.Named(o.kubeconfig, o.clusterContext)
	if err != nil {
		return ends{}, fmt.Errorf("--cluster-context: %w", err)
	}
	var e ends
	if e.hub, err = end(hubConfig, s.ContextName); err != nil {
		return ends{}, err
	}
	if e.remote, err = end(remoteConfig, o.clusterContext); err != nil {
		return ends{}, err
	}
	e.forward, err = tlsaudit.NewForwarder(hubConfig, e.hub.Kube)
	return e, err
}

func end(cfg *rest.Config, name string) (agents.End, error) {
	kube, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return agents.End{}, err
	}
	dyn, err := dynamic.NewForConfig(cfg)
	if err != nil {
		return agents.End{}, err
	}
	return agents.End{Kube: kube, Dynamic: dyn, Context: name, Server: cfg.Host}, nil
}

var clusterName = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,53}[a-z0-9])?$`)

// checkName takes the names the charts take.
func checkName(name string) error {
	if !clusterName.MatchString(name) {
		return fmt.Errorf("cluster %q: the name must be a lowercase DNS label of at most 55 characters", name)
	}
	if slices.Contains([]string{"principal", "jwt"}, name) {
		return fmt.Errorf("cluster %s: the name is a role of the agents' CA in Vault, a cluster cannot use it", name)
	}
	return nil
}
