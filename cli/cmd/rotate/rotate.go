// Package rotate is `ohmlab rotate`.
package rotate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"

	"github.com/this-is-tobi/ohmlab/cli/internal/breakglass"
	"github.com/this-is-tobi/ohmlab/cli/internal/kubeclient"
	"github.com/this-is-tobi/ohmlab/cli/internal/rotate"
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
	journal      string // set from the context
}

var flags struct {
	options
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

  cloud-key     the key of each store's cloud replica (you make the new one)
  vault-root    Vault's root token
  unseal-keys   Vault's unseal keys, then its encryption key

It works from the kubeconfig alone, on a cluster whose Vault bank-vaults
unseals from the Secret vault-operator-system/vault-unseal-keys. Everything is
checked before anything changes, and no value is printed. A run that stops is
finished with --resume.

What it replaces is in the break-glass bundle, so it writes a new one to
--bundle: put it in the password manager, then delete the file. Keep the old
bundle too, for as long as a backup made before the rotation is kept.`,
	Example: `  ohmlab rotate --exposed bundle --dry-run
  ohmlab rotate --exposed bundle --bundle ./bundle.yaml --k3s-token-file inventory/group_vars/.k3sToken
  ohmlab rotate vault-root --bundle ./bundle.yaml --no-k3s
  ohmlab rotate --resume --bundle ./bundle.yaml --no-k3s`,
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
		if o.journal, err = rotate.JournalPath(contextName); err != nil {
			return err
		}
		cs, err := kubernetes.NewForConfig(cfg)
		if err != nil {
			return err
		}
		if env.Dynamic, err = dynamic.NewForConfig(cfg); err != nil {
			return err
		}
		forward, err := tlsaudit.NewForwarder(cfg, cs)
		if err != nil {
			return err
		}
		env.Kube = cs
		env.Vault = func(ctx context.Context, token string) (*vault.Client, func(), error) {
			return vaultconn.Open(ctx, cs, forward, breakglass.VaultNamespace, token)
		}
		return run(ctx, env, contextName, o)
	},
}

func init() {
	f := Cmd.Flags()
	f.StringVar(&flags.exposed, "exposed", "", "what leaked: "+strings.Join(rotate.Exposures(), ", "))
	f.BoolVar(&flags.resume, "resume", false, "finish the run that stopped on this cluster")
	f.BoolVar(&flags.dryRun, "dry-run", false, "print what would be replaced, and change nothing")
	f.StringVar(&flags.bundle, "bundle", "", "write the new break-glass bundle to this new file, mode 0600")
	f.StringVar(&flags.k3sTokenFile, "k3s-token-file", "", "the k3s server token, for the bundle (Ansible writes inventory/group_vars/.k3sToken)")
	f.BoolVar(&flags.noK3s, "no-k3s", false, "leave the k3s token out of the bundle: the cluster is not self-hosted k3s")
	f.StringVar(&flags.kubeconfig, "kubeconfig", "", "path to kubeconfig (default: $KUBECONFIG, then ~/.kube/config)")
	f.StringVar(&flags.context, "context", "", "kubeconfig context (default: the current one)")
	f.BoolVarP(&flags.yes, "yes", "y", false, "go on without asking; a new cloud key still has to be typed")
}

// idle reports whether nothing was asked for.
func (o options) idle() bool { return len(o.items) == 0 && o.exposed == "" && !o.resume }

func list(u *ui.UI) error {
	u.Info("What can be replaced:")
	for _, it := range rotate.Items() {
		u.Info("  %-12s %s", it.Name, it.Summary)
	}
	u.Info("Name one or more, or say what leaked: --exposed %s", strings.Join(rotate.Exposures(), "|"))
	return nil
}

func run(ctx context.Context, env rotate.Env, cluster string, o options) error {
	if o.idle() {
		return list(env.UI)
	}
	journal, names, err := request(ctx, env, o)
	if err != nil {
		return err
	}
	items, err := order(ctx, env, journal, names)
	if err != nil {
		return err
	}
	if len(items) == 0 {
		env.UI.Info("Nothing this command can replace.")
		return stillExposed(env.UI, journal.Exposed)
	}

	var before breakglass.Bundle
	if !o.dryRun {
		if before, err = checkBundle(ctx, env, cluster, o); err != nil {
			return err
		}
	}
	env.UI.Info("On cluster %s:", cluster)
	if err := rotate.Plan(ctx, env, items); err != nil {
		return err
	}
	if o.dryRun {
		_ = stillExposed(env.UI, journal.Exposed)
		return nil
	}
	ok, err := env.UI.ConfirmWord(`Type "rotate" to go on`, "rotate")
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("stopped, nothing was changed")
	}

	runErr := rotate.Run(ctx, env, items, journal, o.journal)
	if runErr != nil {
		runErr = fmt.Errorf("%w\nWhat is done is recorded. Finish with: ohmlab rotate --resume --bundle <new file>%s", runErr, withoutCloudKey(journal.Left()))
	}
	if err := errors.Join(runErr, writeBundle(ctx, env, cluster, o, before)); err != nil {
		return err
	}
	var unfinished error
	if left := journal.Left(); len(left) > 0 {
		unfinished = fmt.Errorf("the run started on %s still has to do %s: ohmlab rotate --resume",
			journal.Started.Local().Format("2 January at 15:04"), strings.Join(left, ", "))
	}
	return errors.Join(unfinished, stillExposed(env.UI, journal.Exposed))
}

// withoutCloudKey says how to go on when the cloud key, which depends on a
// provider and on a copy, holds back what does not.
func withoutCloudKey(left []string) string {
	name := rotate.CloudKey().Name
	if !slices.Contains(left, name) || len(left) == 1 {
		return ""
	}
	others := slices.DeleteFunc(slices.Clone(left), func(l string) bool { return l == name })
	return "\nTo do the rest before the cloud key: ohmlab rotate " + strings.Join(others, " ") + " --bundle <new file>"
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
func request(ctx context.Context, env rotate.Env, o options) (*rotate.Journal, []string, error) {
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
		if names, _, err = rotate.Reach(o.exposed); err != nil {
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
	if errors.Is(err, breakglass.ErrHalfDone) {
		return breakglass.Bundle{}, nil // this run begins by finishing it
	}
	return b, err
}

func collect(ctx context.Context, env rotate.Env, cluster string, o options) (breakglass.Bundle, error) {
	return breakglass.Collect(ctx, env.Kube, cluster, breakglass.Options{K3sTokenFile: o.k3sTokenFile, NoK3s: o.noK3s, Now: env.Now})
}

// writeBundle writes the bundle of now, unless it says what before did. It
// runs after a failure too: a part of the secrets may have changed.
func writeBundle(ctx context.Context, env rotate.Env, cluster string, o options, before breakglass.Bundle) error {
	ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer stop()
	after, err := collect(ctx, env, cluster, o)
	if err == nil {
		before.Generated = after.Generated
		if reflect.DeepEqual(before, after) {
			return nil
		}
		err = breakglass.WriteFile(after, o.bundle)
	}
	if err != nil {
		return fmt.Errorf("no new bundle was written, and the old one may no longer open this cluster. "+
			"Once this is fixed, make one with ohmlab storage break-glass --output <new file>: %w", err)
	}
	env.UI.Info("Wrote %s: put it in the password manager, then delete it. Keep the old bundle for the backups made before today.", o.bundle)
	return nil
}

// stillExposed lists what the run could not replace, and fails when there is
// something: a leak is not dealt with while a door is open.
func stillExposed(u *ui.UI, exposed []string) error {
	var left []string
	for _, leaked := range exposed {
		_, more, err := rotate.Reach(leaked)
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
