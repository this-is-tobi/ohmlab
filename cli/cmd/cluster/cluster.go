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
	"github.com/spf13/pflag"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	"github.com/this-is-tobi/ohmlab/cli/internal/agents"
	"github.com/this-is-tobi/ohmlab/cli/internal/bootstrap"
	"github.com/this-is-tobi/ohmlab/cli/internal/breakglass"
	"github.com/this-is-tobi/ohmlab/cli/internal/config"
	"github.com/this-is-tobi/ohmlab/cli/internal/kubeclient"
	"github.com/this-is-tobi/ohmlab/cli/internal/rotate"
	"github.com/this-is-tobi/ohmlab/cli/internal/runner"
	"github.com/this-is-tobi/ohmlab/cli/internal/tlsaudit"
	"github.com/this-is-tobi/ohmlab/cli/internal/ui"
	"github.com/this-is-tobi/ohmlab/cli/internal/vault"
	"github.com/this-is-tobi/ohmlab/cli/internal/vaultconn"
)

// Cmd is `ohmlab cluster`.
var Cmd = &cobra.Command{
	Use:   "cluster",
	Short: "Add or remove the remote clusters the hub deploys to",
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

var addFlags, removeFlags options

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

var removeCmd = &cobra.Command{
	Use:   "remove <name>",
	Short: "End a cluster's access to the hub",
	Long: `End a remote cluster's access to the hub, whether it is let go or no longer
trusted. Deleting it from Git is not enough: Vault's configuration only adds, so
the cluster would still log in and renew its certificate.

It deletes the cluster's login, role and policy from the hub's Vault, and the
logins of the instances it runs, blocks every certificate Vault has issued to
it, and prints what to delete from Git and what else the cluster may know. It
changes nothing on the cluster, whose workloads go on running.

The hub's principal restarts once, which ends the logins made before: the agents
of the other clusters are back within a minute or two.

While the hub still declares the cluster it cuts it off all the same, and exits
non-zero: delete the cluster from Git, let the hub sync, and run it again.

The hub is the workspace's context, as for ohmlab cluster add. It reads Vault's
root token from the Secret vault-operator-system/vault-unseal-keys, as ohmlab
rotate does.`,
	Example: `  ohmlab cluster remove nonprod --dry-run
  ohmlab cluster remove nonprod`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		noColor, _ := cmd.Flags().GetBool("no-color")
		return remove(ctx, newUI(noColor, removeFlags.yes), args[0], removeFlags)
	},
}

// hubFlags are what both commands take.
func hubFlags(f *pflag.FlagSet, o *options) {
	config.AddFlags(f, &o.workspace)
	for _, name := range []string{"inventory", "vault-password-file"} {
		_ = f.MarkHidden(name) // no Ansible runs
	}
	f.Lookup("instance").Usage = "the hub's instance (default: instance in " + config.DefaultPath + ", else the only one that runs the ohmlab app)"
	f.StringVar(&o.workspace.ContextName, "context", "", "the hub's kubeconfig context (default: $KUBE_CONTEXT_NAME, contextName in "+config.DefaultPath+", else ohmlab)")
	f.StringVar(&o.kubeconfig, "kubeconfig", "", "path to kubeconfig (default: $KUBECONFIG, then ~/.kube/config)")
}

func init() {
	f := removeCmd.Flags()
	hubFlags(f, &removeFlags)
	_ = f.MarkHidden("product") // nothing is installed
	f.BoolVar(&removeFlags.dryRun, "dry-run", false, "print what would be removed, and change nothing")
	f.BoolVarP(&removeFlags.yes, "yes", "y", false, "remove without asking")

	f = addCmd.Flags()
	hubFlags(f, &addFlags)
	f.StringVar(&addFlags.clusterContext, "cluster-context", "", "the cluster's kubeconfig context (required)")
	f.StringVar(&addFlags.chart, "chart", "", "a chart directory to install instead of the one the instance's argocd-agent entry names")
	f.StringVar(&addFlags.values, "values", "", "the agent's values file, for an instance that keeps its values in another repository")
	f.DurationVar(&addFlags.timeout, "timeout", 15*time.Minute, "how long to wait for the hub, for its Vault, and for what the hub sends")
	f.BoolVar(&addFlags.dryRun, "dry-run", false, "check and print what would be done, and change no cluster")
	f.BoolVarP(&addFlags.yes, "yes", "y", false, "install without asking")
	Cmd.AddCommand(addCmd, removeCmd)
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

func remove(ctx context.Context, u *ui.UI, name string, o options) error {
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
	hub, forward, err := connectHub(o, s)
	if err != nil {
		return err
	}
	r := agents.Remove{Cluster: name, Hub: hub, UI: u, DryRun: o.dryRun, Now: time.Now, Timeout: 5 * time.Minute,
		Vault: func(ctx context.Context) (*vault.Client, func(), error) {
			return rotate.Root(ctx, rotate.Env{Kube: hub.Kube, UI: u, Vault: func(ctx context.Context, token string) (*vault.Client, func(), error) {
				return vaultconn.Open(ctx, hub.Kube, forward, breakglass.VaultNamespace, token)
			}})
		}}
	// Cutting a cluster off cannot wait for a repository in order.
	if repository, err := agents.ReadRepository(s.Instances, s.Instance, name); err != nil {
		u.Warn("the instances repository is not read: %v", err)
	} else {
		r.Repository = &repository
	}
	return r.Run(ctx)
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
	var e ends
	var err error
	if e.hub, e.forward, err = connectHub(o, s); err != nil {
		return ends{}, err
	}
	cfg, err := kubeclient.Named(o.kubeconfig, o.clusterContext)
	if err != nil {
		return ends{}, fmt.Errorf("--cluster-context: %w", err)
	}
	e.remote, err = end(cfg, o.clusterContext)
	return e, err
}

func connectHub(o options, s config.Settings) (agents.End, tlsaudit.ForwardFunc, error) {
	cfg, err := kubeclient.Named(o.kubeconfig, s.ContextName)
	if err != nil {
		return agents.End{}, nil, fmt.Errorf("the hub: %w: set contextName in %s, or pass --context", err, config.DefaultPath)
	}
	hub, err := end(cfg, s.ContextName)
	if err != nil {
		return agents.End{}, nil, err
	}
	forward, err := tlsaudit.NewForwarder(cfg, hub.Kube)
	return hub, forward, err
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
