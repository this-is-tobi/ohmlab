// Package rotate is `ohmlab rotate`.
package rotate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"

	"github.com/this-is-tobi/ohmlab/cli/internal/agents"
	"github.com/this-is-tobi/ohmlab/cli/internal/breakglass"
	"github.com/this-is-tobi/ohmlab/cli/internal/config"
	"github.com/this-is-tobi/ohmlab/cli/internal/kubeclient"
	"github.com/this-is-tobi/ohmlab/cli/internal/provision"
	"github.com/this-is-tobi/ohmlab/cli/internal/rotate"
	"github.com/this-is-tobi/ohmlab/cli/internal/runner"
	"github.com/this-is-tobi/ohmlab/cli/internal/tlsaudit"
	"github.com/this-is-tobi/ohmlab/cli/internal/ui"
	"github.com/this-is-tobi/ohmlab/cli/internal/vault"
	"github.com/this-is-tobi/ohmlab/cli/internal/vaultconn"
)

type options struct {
	items        []string
	exposed      string
	resume       bool
	dryRun       bool
	bundle       string
	k3sTokenFile string
	noK3s        bool
	// For agent-certificates.
	clusters, contexts []string
	blockOnly          bool
	// Set from the cluster.
	journal string
	inUse   func(ctx context.Context, token string) error
}

var flags struct {
	options
	workspace           config.Flags
	kubeconfig, context string
	yes                 bool
}

// Cmd is `ohmlab rotate`.
var Cmd = &cobra.Command{
	Use:   "rotate [<item>...]",
	Short: "Replace secrets after a leak",
	Long: `Replace the secrets that open the platform, after a leak or a suspicion of one.
Name the items, or say what leaked with --exposed: the command then works out
what to replace, and lists what is still exposed and has to be done by hand.
With neither, it lists both.

  cloud-key          the key of each store's cloud replica (you make the new one)
  vault-root         Vault's root token
  unseal-keys        Vault's unseal keys, then its encryption key
  agent-certificates the certificates the agents of remote clusters call this
                     hub with: every other one Vault issued is refused
  k3s-token          the token k3s nodes join with: k3s restarts on every node
  replica-passwords  the passwords of each store's cloud replica: everything is
                     copied again, which can take hours

It works from the kubeconfig, on a cluster whose Vault bank-vaults unseals from
the Secret vault-operator-system/vault-unseal-keys. agent-certificates also
needs the context of each remote cluster (--cluster-context), and k3s-token
ansible-playbook with the workspace's inventory, vault password file and product
checkout, as ohmlab provision does. Everything is checked before anything
changes, and no value is printed. A run that stops is finished with --resume.

What it replaces is in the break-glass bundle, agent-certificates aside, so it
writes a new one to --bundle: put it in the password manager, then delete the
file. Keep the old bundle too, for as long as a backup made before the rotation
is kept.`,
	Example: `  ohmlab rotate --exposed bundle --dry-run
  ohmlab rotate --exposed bundle --bundle ./bundle.yaml
  ohmlab rotate vault-root --bundle ./bundle.yaml --no-k3s
  ohmlab rotate agent-certificates --cluster prod --cluster-context prod-admin
  ohmlab rotate --resume --bundle ./bundle.yaml`,
	RunE: func(cmd *cobra.Command, args []string) error {
		// An interrupt ends the run between two calls, so that what must be
		// undone is, and the journal says where it stopped.
		ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
		defer stop()
		noColor, _ := cmd.Flags().GetBool("no-color")
		mode, color := ui.Detect(os.Stdout, noColor)
		env := rotate.Env{UI: ui.New(ui.Options{Mode: mode, Color: color, Yes: flags.yes}), Now: time.Now}
		o := flags.options
		o.items = args
		if o.idle() {
			return list(env.UI)
		}
		cfg, contextName, err := kubeclient.Load(flags.kubeconfig, flags.context)
		if err != nil {
			return err
		}
		cs, err := kubernetes.NewForConfig(cfg)
		if err != nil {
			return err
		}
		system, err := cs.CoreV1().Namespaces().Get(ctx, metav1.NamespaceSystem, metav1.GetOptions{})
		if err != nil {
			return fmt.Errorf("reach the cluster of context %s: %w", contextName, err)
		}
		if o.journal, err = rotate.JournalPath(contextName, string(system.UID)); err != nil {
			return err
		}
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		settings, _, err := config.Resolve(cwd, flags.workspace, os.Getenv)
		if err != nil {
			return err
		}
		env.Nodes = nodes(runner.Exec{}, env.UI, os.Stdout, os.Stderr, settings, os.Getenv, !color)
		if env.Dynamic, err = dynamic.NewForConfig(cfg); err != nil {
			return err
		}
		forward, err := tlsaudit.NewForwarder(cfg, cs)
		if err != nil {
			return err
		}
		o.inUse = breakglass.TokenInUse(cfg, func(m string) { env.UI.Warn("%s", m) })
		env.Kube = cs
		env.Vault = func(ctx context.Context, token string) (*vault.Client, func(), error) {
			return vaultconn.Open(ctx, cs, forward, breakglass.VaultNamespace, token)
		}
		env.Agents = rotate.AgentAccess{Timeout: 5 * time.Minute, Steady: steady, Connect: func(_ context.Context, name string) (kubernetes.Interface, dynamic.Interface, error) {
			return connectRemote(flags.kubeconfig, name)
		}}
		return run(ctx, env, contextName, o)
	},
}

func init() {
	f := Cmd.Flags()
	config.AddFlags(f, &flags.workspace)
	// The inventory says where the playbook runs, not an instance.
	for _, name := range []string{"instance", "instances"} {
		_ = f.MarkHidden(name)
	}
	f.StringVar(&flags.exposed, "exposed", "", "what leaked: "+strings.Join(rotate.Exposures(), ", "))
	f.BoolVar(&flags.resume, "resume", false, "finish the run that stopped on this cluster")
	f.BoolVar(&flags.dryRun, "dry-run", false, "print what would be replaced, and change nothing")
	f.StringVar(&flags.bundle, "bundle", "", "write the new break-glass bundle to this new file, mode 0600")
	f.StringVar(&flags.k3sTokenFile, "k3s-token-file", "", "the k3s server token, for the bundle (default: group_vars/.k3sToken in the inventory, where Ansible writes it)")
	f.BoolVar(&flags.noK3s, "no-k3s", false, "leave the k3s token out of the bundle: the cluster is not self-hosted k3s")
	f.StringArrayVar(&flags.clusters, "cluster", nil, "agent-certificates: a remote cluster to do, once per cluster (default: every one the hub declares)")
	f.StringArrayVar(&flags.contexts, "cluster-context", nil, "agent-certificates: a remote cluster's kubeconfig context, as <cluster>=<context>, or the context alone for a single cluster")
	f.BoolVar(&flags.blockOnly, "block-only", false, "agent-certificates: cut off the clusters that have no --cluster-context, from the hub alone")
	f.StringVar(&flags.kubeconfig, "kubeconfig", "", "path to kubeconfig (default: $KUBECONFIG, then ~/.kube/config)")
	f.StringVar(&flags.context, "context", "", "kubeconfig context (default: the current one)")
	f.BoolVarP(&flags.yes, "yes", "y", false, "go on without asking; a new cloud key still has to be typed")
}

// steady is longer than an agent's probe takes to see that the hub refuses it:
// three looks, ten seconds apart.
const steady = 45 * time.Second

func connectRemote(kubeconfig, name string) (kubernetes.Interface, dynamic.Interface, error) {
	cfg, err := kubeclient.Named(kubeconfig, name)
	if err != nil {
		return nil, nil, err
	}
	kube, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, nil, err
	}
	dyn, err := dynamic.NewForConfig(cfg)
	return kube, dyn, err
}

// nodes runs the playbook of the workspace's product on its inventory.
func nodes(r runner.Runner, u *ui.UI, out, errOut io.Writer, s config.Settings, getenv func(string) string, noColor bool) rotate.Nodes {
	o := provision.Options{Product: s.Product, Playbook: provision.DefaultPlaybook(s.Product), Inventory: s.Inventory,
		VaultPasswordFile: s.VaultPasswordFile, Tags: []string{provision.RotateTokenTag}, NoColor: noColor}
	play := provision.PlaybookCommand(o)
	return rotate.Nodes{
		TokenFile: filepath.Join(s.Inventory, "group_vars", ".k3sToken"),
		Play:      play.String(),
		Check: func() error {
			if problems := provision.Problems(o); len(problems) > 0 {
				return problems[0]
			}
			if ok, err := provision.HasTag(o.Playbook, provision.RotateTokenTag); err != nil {
				return err
			} else if !ok {
				return fmt.Errorf("%s has no play tagged %s: update the checkout of ohmlab in %s", o.Playbook, provision.RotateTokenTag, s.Product)
			}
			// Ansible adds the first to --tags, and takes the second from it.
			for _, name := range []string{"ANSIBLE_RUN_TAGS", "ANSIBLE_SKIP_TAGS"} {
				if getenv(name) != "" {
					return fmt.Errorf("$%s is set, and changes what the playbook runs: unset it", name)
				}
			}
			if _, err := r.LookPath(play.Name); err != nil {
				return fmt.Errorf("%s is not installed: only the product's playbook reaches the nodes", play.Name)
			}
			return nil
		},
		Rotate: func(ctx context.Context) error {
			c := play
			// Off a terminal, stdout carries one JSON record per line.
			c.Stdout, c.Stderr = errOut, errOut
			if u.Human() {
				c.Stdout = out
			}
			return provision.Failure(ctx, r.Run(ctx, c))
		},
	}
}

// idle reports whether nothing was asked for.
func (o options) idle() bool { return len(o.items) == 0 && o.exposed == "" && !o.resume }

func list(u *ui.UI) error {
	u.Info("What can be replaced:")
	for _, it := range rotate.Items() {
		u.Info("  %-18s %s", it.Name, it.Summary)
	}
	u.Info("Name one or more, or say what leaked: --exposed %s", strings.Join(rotate.Exposures(), "|"))
	return nil
}

func run(ctx context.Context, env rotate.Env, cluster string, o options) error {
	if o.idle() {
		return list(env.UI)
	}
	declared, err := agents.Declared(ctx, env.Dynamic)
	if err != nil {
		return err
	}
	hasAgents := len(declared) > 0
	journal, names, err := request(ctx, env, o, hasAgents)
	if err != nil {
		return err
	}
	if env.Agents, err = agentAccess(env, o, journal, names, declared); err != nil {
		return err
	}
	// Its last clusters may have left Git.
	names = slices.DeleteFunc(names, func(name string) bool { return slices.Contains(journal.Done, name) })
	items, err := order(ctx, env, journal, names)
	if err != nil {
		return err
	}
	// Resumed with nothing left, a run still lacks its bundle.
	if len(items) == 0 && !o.resume {
		env.UI.Info("Nothing this command can replace.")
		return stillExposed(env.UI, journal.Exposed, hasAgents)
	}

	bundled := slices.ContainsFunc(items, func(it rotate.Item) bool { return !it.OutsideBundle })
	// Resumed with nothing left, a run has its bundle to write.
	if len(items) == 0 {
		bundled = journal.Owed || needBundle(journal.Requested)
	}
	var before breakglass.Bundle
	if !o.dryRun && bundled {
		if o.k3sTokenFile, err = tokenFile(ctx, env, items, o); err != nil {
			return err
		}
		// The servers do not agree on the token while it is being replaced.
		if slices.Contains(journal.Left(), rotate.K3sToken().Name) {
			o.inUse = nil
		}
		if before, err = checkBundle(ctx, env, cluster, o); err != nil {
			return err
		}
	}
	env.UI.Info("On cluster %s:", cluster)
	switch {
	case len(items) == 0 && bundled:
		env.UI.Info("Everything is replaced, and the bundle is still to write.")
	case len(items) == 0:
		env.UI.Info("Everything is replaced.")
	}
	if err := rotate.Plan(ctx, env, items); err != nil {
		return err
	}
	if o.dryRun {
		_ = stillExposed(env.UI, journal.Exposed, hasAgents)
		return nil
	}
	if len(items) > 0 {
		ok, err := env.UI.ConfirmWord(`Type "rotate" to go on`, "rotate")
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("stopped, nothing was changed")
		}
	}

	owed, done := journal.Owed || len(items) == 0, len(journal.Done)
	journal.Owed = journal.Owed || bundled
	o.inUse = nil // asked once, before anything changed
	runErr := rotate.Run(ctx, env, items, journal, o.journal)
	var bundleErr error
	if bundled {
		bundleErr = writeBundle(ctx, env, cluster, o, before, owed || len(journal.Done) > done)
		journal.Owed = bundleErr != nil
	}
	left := journal.Left()
	if runErr != nil {
		runErr = fmt.Errorf("%w\nWhat is done is recorded. Finish with: %s%s", runErr, resume(journal), theRest(left))
	}
	if err := errors.Join(runErr, bundleErr); err != nil {
		return errors.Join(err, journal.Save(o.journal))
	}
	if len(left) == 0 && !journal.Owed {
		return errors.Join(os.Remove(o.journal), stillExposed(env.UI, journal.Exposed, hasAgents))
	}
	unfinished := fmt.Errorf("the run started on %s still has to do %s: %s",
		journal.Started.Local().Format("2 January at 15:04"), toDo(journal), resume(journal))
	return errors.Join(unfinished, journal.Save(o.journal), stillExposed(env.UI, journal.Exposed, hasAgents))
}

// agentAccess settles which remote clusters agent-certificates does, and has
// the journal follow them.
func agentAccess(env rotate.Env, o options, journal *rotate.Journal, names []string, declared []agents.Cluster) (rotate.AgentAccess, error) {
	a := env.Agents
	item := rotate.AgentCertificates().Name
	if !slices.Contains(names, item) {
		if len(o.clusters) > 0 || len(o.contexts) > 0 || o.blockOnly {
			return a, fmt.Errorf("--cluster, --cluster-context and --block-only are for %s, which this run does not replace", item)
		}
		return a, nil
	}
	wanted := o.clusters
	// A cluster can have left Git since the run that stopped.
	journal.Clusters = slices.DeleteFunc(journal.Clusters, func(name string) bool {
		gone := !slices.ContainsFunc(declared, func(c agents.Cluster) bool { return c.Name == name })
		if gone {
			env.UI.Warn("the hub no longer declares the cluster %s, which an earlier run was to do: make sure it is cut off, with ohmlab cluster remove %s", name, name)
		}
		return gone
	})
	if o.resume && len(wanted) == 0 {
		if len(journal.Clusters) == 0 {
			journal.Done = append(journal.Done, item)
			return a, nil
		}
		wanted = journal.Clusters
	}
	var err error
	if a.Clusters, err = rotate.AgentClusters(declared, wanted); err != nil {
		return a, err
	}
	journal.AddClusters(a.Clusters)
	a.Contexts, a.BlockOnly = o.contexts, o.blockOnly
	return a, nil
}

// toDo names what a run still has to do.
func toDo(j *rotate.Journal) string {
	left := j.Left()
	if len(left) == 0 {
		return "its bundle"
	}
	for i, name := range left {
		if name == rotate.AgentCertificates().Name && len(j.Clusters) > 0 {
			left[i] = fmt.Sprintf("%s (%s)", name, strings.Join(j.Clusters, ", "))
		}
	}
	return strings.Join(left, ", ")
}

// resume is the command that finishes a run.
func resume(j *rotate.Journal) string {
	out := "ohmlab rotate --resume"
	if slices.Contains(j.Left(), rotate.AgentCertificates().Name) {
		out += " --cluster-context <cluster>=<context>"
	}
	if j.Owed || needBundle(j.Left()) {
		out += " --bundle <new file>"
	}
	return out
}

// needBundle reports whether one of the items is in the break-glass bundle.
func needBundle(names []string) bool {
	items, _ := rotate.Pick(names)
	return slices.ContainsFunc(items, func(it rotate.Item) bool { return !it.OutsideBundle })
}

// theRest says how to go on when an item that needs more than the cluster (the
// cloud key its provider, the certificates every remote cluster, the k3s token
// every node) holds back what does not.
func theRest(left []string) string {
	items, err := rotate.Pick(left)
	if err != nil || len(items) < 2 {
		return ""
	}
	stuck := items[0].Name
	if !slices.Contains([]string{rotate.CloudKey().Name, rotate.AgentCertificates().Name, rotate.K3sToken().Name}, stuck) {
		return ""
	}
	var others []string
	for _, it := range items[1:] {
		others = append(others, it.Name)
	}
	out := "\nTo do the rest before " + stuck + ": ohmlab rotate " + strings.Join(others, " ")
	if needBundle(others) {
		out += " --bundle <new file>"
	}
	return out
}

// tokenFile settles where the bundle takes the k3s token from: the file the
// playbook keeps it in, unless another one is named.
func tokenFile(ctx context.Context, env rotate.Env, items []rotate.Item, o options) (string, error) {
	kept := env.Nodes.TokenFile
	if slices.ContainsFunc(items, func(it rotate.Item) bool { return it.Name == rotate.K3sToken().Name }) {
		k3s, err := rotate.RunsK3s(ctx, env)
		switch {
		case err != nil:
			return "", err
		case !k3s:
		case o.noK3s:
			return "", errors.New("--no-k3s: this run replaces the k3s token, which the bundle has to hold")
		case o.k3sTokenFile != "" && !sameFile(o.k3sTokenFile, kept):
			return "", fmt.Errorf("--k3s-token-file: the playbook writes the new token to %s: leave the flag out", kept)
		default:
			return kept, nil
		}
	}
	if o.noK3s || o.k3sTokenFile != "" {
		return o.k3sTokenFile, nil
	}
	if _, err := os.Stat(kept); err != nil {
		return "", nil
	}
	return kept, nil
}

func sameFile(a, b string) bool {
	one, err := os.Stat(a)
	other, otherErr := os.Stat(b)
	return err == nil && otherErr == nil && os.SameFile(one, other)
}

// order returns the items named, in the order to take them. Unseal keys a run
// left half replaced come first, asked for or not: until they are settled the
// other items work with keys Vault may no longer take.
func order(ctx context.Context, env rotate.Env, journal *rotate.Journal, names []string) ([]rotate.Item, error) {
	if len(names) == 0 {
		return nil, nil
	}
	staged, err := rotate.HalfDone(ctx, env)
	if err != nil {
		return nil, err
	}
	first := rotate.UnsealKeys().Name
	if staged && !slices.Contains(names, first) {
		names = append(slices.Clone(names), first)
		journal.Add([]string{first}, "")
	}
	items, err := rotate.Pick(names)
	if staged {
		env.UI.Info("An earlier run stopped halfway through the unseal keys: they come first.")
		slices.SortStableFunc(items, func(a, b rotate.Item) int {
			switch first {
			case a.Name:
				return -1
			case b.Name:
				return 1
			}
			return 0
		})
	}
	return items, err
}

// request works out the items to replace, and the journal of the run: the one
// a stopped run left, if any, so that nothing it was asked for is forgotten.
func request(ctx context.Context, env rotate.Env, o options, hasAgents bool) (*rotate.Journal, []string, error) {
	asked := 0
	for _, set := range []bool{len(o.items) > 0, o.exposed != "", o.resume} {
		if set {
			asked++
		}
	}
	if asked > 1 {
		return nil, nil, errors.New("items, --exposed and --resume exclude each other")
	}
	names := o.items
	if o.exposed != "" {
		var err error
		if names, _, err = rotate.Reach(o.exposed, hasAgents); err != nil {
			return nil, nil, err
		}
	}
	if _, err := rotate.Pick(names); err != nil {
		return nil, nil, err
	}
	journal, err := rotate.LoadJournal(o.journal)
	if err != nil {
		return nil, nil, err
	}
	if o.resume {
		if journal != nil {
			return journal, journal.Left(), nil
		}
		// The run may have started on another computer.
		staged, err := rotate.HalfDone(ctx, env)
		if err != nil {
			return nil, nil, err
		}
		if !staged {
			return nil, nil, errors.New("no run is recorded on this computer, and none stopped halfway through the unseal keys: name what to replace, or say what leaked with --exposed")
		}
		names = []string{rotate.UnsealKeys().Name}
	}
	if journal == nil {
		journal = &rotate.Journal{Started: env.Now()}
	}
	journal.Add(names, o.exposed)
	return journal, names, nil
}

// checkBundle makes sure the bundle can be written once the secrets changed,
// and returns the one of now.
func checkBundle(ctx context.Context, env rotate.Env, cluster string, o options) (breakglass.Bundle, error) {
	if o.bundle == "" {
		return breakglass.Bundle{}, errors.New("pass --bundle <new file>: the break-glass bundle in the password manager will no longer open this cluster")
	}
	if o.noK3s && o.k3sTokenFile != "" {
		return breakglass.Bundle{}, errors.New("--k3s-token-file and --no-k3s exclude each other")
	}
	if _, err := os.Lstat(o.bundle); err == nil {
		return breakglass.Bundle{}, fmt.Errorf("--bundle: %s exists, name a new file", o.bundle)
	}
	if dir, err := os.Stat(filepath.Dir(o.bundle)); err != nil || !dir.IsDir() {
		return breakglass.Bundle{}, fmt.Errorf("--bundle: %s is not in a folder that exists", o.bundle)
	}
	b, err := collect(ctx, env, cluster, o)
	if !errors.Is(err, breakglass.ErrHalfDone) {
		return b, err
	}
	// This run begins by finishing it. The token is known all the same.
	if o.noK3s {
		return breakglass.Bundle{}, nil
	}
	token, err := os.ReadFile(o.k3sTokenFile)
	return breakglass.Bundle{K3s: &breakglass.K3s{Token: strings.TrimSpace(string(token))}}, err
}

func collect(ctx context.Context, env rotate.Env, cluster string, o options) (breakglass.Bundle, error) {
	return breakglass.Collect(ctx, env.Kube, cluster, breakglass.Options{K3sTokenFile: o.k3sTokenFile, NoK3s: o.noK3s, InUse: o.inUse, Now: env.Now})
}

// writeBundle writes the bundle of now, unless it says what before did and
// none is owed. It runs after a failure too: a part of the secrets may have
// changed.
func writeBundle(ctx context.Context, env rotate.Env, cluster string, o options, before breakglass.Bundle, owed bool) error {
	ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer stop()
	after, err := collect(ctx, env, cluster, o)
	if err == nil {
		before.Generated = after.Generated
		if !owed && reflect.DeepEqual(before, after) {
			env.UI.Info("No bundle was written: nothing in it changed.")
			return nil
		}
		if before.K3s != nil && after.K3s != nil && before.K3s.Token != after.K3s.Token {
			after.K3s.PreviousTokens = []breakglass.PreviousToken{breakglass.ReplacedToken(before.K3s.Token, env.Now())}
		}
		err = breakglass.WriteFile(after, o.bundle)
	}
	if err != nil {
		return fmt.Errorf("no new bundle was written, and the old one may no longer open this cluster. "+
			"Once this is fixed, write one with ohmlab rotate --resume --bundle <new file>: %w", err)
	}
	env.UI.Info("Wrote %s: put it in the password manager, then delete it. Keep the old bundle for the backups made before today.", o.bundle)
	return nil
}

// stillExposed lists what the run could not replace, and fails when there is
// something: a leak is not dealt with while a door is open.
func stillExposed(u *ui.UI, exposed []string, hasAgents bool) error {
	var left []string
	for _, leaked := range exposed {
		_, more, err := rotate.Reach(leaked, hasAgents)
		if err != nil {
			return err
		}
		for _, m := range more {
			if !slices.Contains(left, m) {
				left = append(left, m)
			}
		}
	}
	if len(left) == 0 {
		return nil
	}
	u.Warn("this command does not replace the rest of what leaked:")
	for _, l := range left {
		u.Info("  - %s", l)
	}
	return errors.New("something that leaked is still exposed: see the list above")
}
