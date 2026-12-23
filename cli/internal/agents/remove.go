package agents

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/dynamic"

	"github.com/this-is-tobi/ohmlab/cli/internal/ui"
	"github.com/this-is-tobi/ohmlab/cli/internal/vault"
)

const (
	// agentLogin and instanceLogin start the names of the logins a cluster has
	// in the hub's Vault: its agent's, and one for each instance it runs.
	agentLogin    = "jwt-agent-"
	instanceLogin = "jwt-"
)

// Remove ends a cluster's access to the hub: Vault's configuration only adds,
// so a cluster deleted from Git still logs in and renews its certificate.
type Remove struct {
	Cluster string
	Hub     End
	// Repository tells what to delete from Git, nil when it cannot be read.
	Repository *Repository
	UI         *ui.UI
	// Vault opens the hub's Vault with its root token.
	Vault func(ctx context.Context) (*vault.Client, func(), error)
	// Timeout is how long the hub's principal may take to start again.
	Timeout time.Duration
	DryRun  bool
	Now     func() time.Time
}

// Run ends the access. It changes nothing on the cluster, and is an error
// while the hub still declares it: Vault would be given its login again.
func (r Remove) Run(ctx context.Context) error {
	declared, err := Declared(ctx, r.Hub.Dynamic)
	if err != nil {
		return err
	}
	hub, err := principalOf(ctx, r.Hub.Dynamic)
	if err != nil {
		return err
	}
	client, stop, err := r.Vault(ctx)
	if err != nil {
		return err
	}
	defer stop()
	login, policy := agentLogin+r.Cluster, "argocd-agent-"+r.Cluster

	auths, err := client.Auths(ctx)
	if err != nil {
		return err
	}
	theirs, stay, unclaimed := r.instanceLogins(auths)

	still := slices.ContainsFunc(declared, func(c Cluster) bool { return c.Name == r.Cluster })
	if !still {
		if known, err := r.inVault(ctx, client, hub.Mount, slices.Contains(auths, login)); err != nil {
			return err
		} else if !known {
			var names []string
			for _, c := range declared {
				names = append(names, c.Name)
			}
			return fmt.Errorf("the hub and its Vault know no cluster %s (the hub declares: %s)", r.Cluster, cmp.Or(strings.Join(names, ", "), "none"))
		}
	}

	r.UI.Info("On the hub of context %s (%s), this ends the access of the cluster %s:", r.Hub.Context, r.Hub.Server, r.Cluster)
	r.UI.Info("  delete its login %s, its role %s/roles/%s and its policy %s from Vault", login, hub.Mount, r.Cluster, policy)
	if len(theirs) > 0 {
		r.UI.Info("  delete the logins of its instances: %s. Their apps keep the secrets they have, and get no other", strings.Join(theirs, ", "))
	}
	if len(stay) > 0 {
		r.UI.Info("  its instances keep their logins: %s, as Git still lists the cluster in spokeClusters, without an agent", strings.Join(stay, ", "))
	}
	r.UI.Info("  block every certificate Vault has issued to it")
	if hub.Namespace != "" {
		r.UI.Info("  end the logins made with them: the hub's principal restarts with another signing key, and the other clusters' agents are back within a minute or two")
	}
	r.UI.Info("Its agent is then refused. What runs on the cluster goes on running, and nothing is deleted there.")
	r.git()
	if r.DryRun {
		return nil
	}
	ok, err := r.UI.ConfirmWord(fmt.Sprintf("Type %q to go on", r.Cluster), r.Cluster)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("stopped, nothing was changed")
	}

	// In this order: once all three are gone nothing more can be issued, and
	// the list is whole.
	step := r.UI.Step("Delete its logins, role and policy")
	for _, l := range append(theirs, login) {
		if err = client.DisableAuth(ctx, l); err != nil {
			break
		}
	}
	if err == nil {
		err = client.DeletePKIRole(ctx, hub.Mount, r.Cluster)
	}
	if err == nil {
		err = client.DeletePolicy(ctx, policy)
	}
	if err := step.Done(err); err != nil {
		return err
	}
	step = r.UI.Step("Block its certificates")
	if err := step.Done(r.block(ctx, client, hub)); err != nil {
		return err
	}
	if hub.Namespace != "" {
		step = r.UI.Step("End the logins made before")
		if err := step.Done(r.endSessions(ctx, hub)); err != nil {
			return fmt.Errorf("%w\nWhoever logged in with one of its certificates may still be in: run this again", err)
		}
	}
	r.left(unclaimed)
	if still {
		return fmt.Errorf("%s is cut off, but the hub still declares it, and Vault would be given its login again: delete it from Git, let the hub sync, and run this again", r.Cluster)
	}
	r.UI.Info("%s is cut off from the hub.", r.Cluster)
	return nil
}

// inVault reports whether Vault has something of a cluster the hub does not
// declare.
func (r Remove) inVault(ctx context.Context, client *vault.Client, mount string, hasLogin bool) (bool, error) {
	if hasLogin {
		return true, nil
	}
	if ok, err := client.HasPKIRole(ctx, mount, r.Cluster); ok || err != nil {
		return ok, err
	}
	certs, err := client.IssuedCertificates(ctx, mount)
	return len(IssuedTo(certs, r.Cluster, r.Now())) > 0, err
}

func (r Remove) block(ctx context.Context, client *vault.Client, hub Cluster) error {
	certs, err := client.IssuedCertificates(ctx, hub.Mount)
	if err != nil {
		return err
	}
	theirs := IssuedTo(certs, r.Cluster, r.Now())
	if hub.Namespace == "" {
		if len(theirs) > 0 {
			r.UI.Warn("the hub runs no principal, so nothing is blocked: run this again before you turn agentPrincipal on")
		}
		return nil
	}
	return Block(ctx, r.Hub.Kube, hub.Namespace, r.Cluster, theirs)
}

func (r Remove) endSessions(ctx context.Context, hub Cluster) error {
	ctx, stop := context.WithTimeout(ctx, r.Timeout)
	defer stop()
	return EndSessions(ctx, r.Hub.Kube, r.Hub.Dynamic, hub.Namespace, r.Now())
}

// instanceLogins sorts the instances' logins Vault has: this cluster's, those
// it keeps, and those Git gives to none, which may be this cluster's from
// before.
func (r Remove) instanceLogins(auths []string) (theirs, stay, unclaimed []string) {
	var own, kept, others []string
	if r.Repository != nil {
		own, kept, others = r.Repository.instanceLogins()
	}
	for _, login := range auths {
		switch {
		case !strings.HasPrefix(login, instanceLogin) || strings.HasPrefix(login, agentLogin) || slices.Contains(others, login):
		case slices.Contains(own, login):
			theirs = append(theirs, login)
		case slices.Contains(kept, login):
			stay = append(stay, login)
		default:
			unclaimed = append(unclaimed, login)
		}
	}
	return theirs, stay, unclaimed
}

// left says what this does not end.
func (r Remove) left(unclaimed []string) {
	if len(unclaimed) > 0 {
		why := "no cluster of the repository has them"
		if r.Repository == nil {
			why = "the repository, which says whose they are, is not read"
		}
		r.UI.Warn("Vault has other logins for instances, and %s. An instance %s ran still reads its secrets with its own. End those that were its:", why, r.Cluster)
		for _, login := range unclaimed {
			r.UI.Info("  vault auth disable %s", login)
		}
	}
	r.UI.Info("What the cluster has read it may have kept: if you no longer trust it, replace the secrets of its instances, and the passwords of the Git repositories the hub gave it.")
}

func (r Remove) git() {
	if r.Repository == nil {
		r.UI.Info("Delete the cluster from Git too: clusters.%[1]s and the projects that name it in the hub's ohmlab values, its entry of spokeClusters in its vault-operator values, and its instances.", r.Cluster)
		return
	}
	if mentions := r.Repository.Mentions(); len(mentions) > 0 {
		r.UI.Info("To delete from Git:")
		for _, m := range mentions {
			r.UI.Info("  %s", m)
		}
	}
}

// principalOf is where the hub's principal runs and the engine that signs for
// it. Without one the namespace is empty and the engine the chart's default.
func principalOf(ctx context.Context, dyn dynamic.Interface) (Cluster, error) {
	all, err := dyn.Resource(pkiSecrets).List(ctx, metav1.ListOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return Cluster{}, fmt.Errorf("list the VaultPKISecrets: %w", err)
	}
	if err == nil {
		for _, o := range all.Items {
			if o.GetName() == principalName+"-tls" {
				mount, _, _ := unstructured.NestedString(o.Object, "spec", "mount")
				return Cluster{Namespace: o.GetNamespace(), Secret: o.GetName(), Mount: mount}, nil
			}
		}
	}
	return Cluster{Mount: "pki-agents"}, nil
}
