package agents

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/this-is-tobi/ohmlab/cli/internal/vault"
)

// removal is the hub of newWorld, with a second cluster whose name starts the
// same, and a certificate for each.
func removal(t *testing.T, declared ...string) (*world, Remove) {
	t.Helper()
	w := newWorld(t)
	w.AddAgentCluster(t, "prod-eu")
	w.IssueFor(t, "prod", time.Hour)
	w.IssueFor(t, "prod", time.Hour)
	w.IssueFor(t, "prod-eu", time.Hour)
	principalTLS := pkiSecret("argocd-agent-principal-tls", nil)
	objs := []runtime.Object{principalTLS}
	for _, name := range declared {
		objs = append(objs, clusterSecret(name))
	}
	w.add.Hub.Dynamic = dynamicWith(objs...)
	w.answer("prod\n")
	return w, Remove{Cluster: "prod", Hub: w.add.Hub, Repository: &w.add.Repository, UI: w.add.UI, Now: time.Now,
		Vault: func(ctx context.Context) (*vault.Client, func(), error) {
			c, stop, err := newWorldVault(w)(ctx)
			c.UseToken(w.RootToken)
			return c, stop, err
		}}
}

func (w *world) blocked(t *testing.T) int {
	t.Helper()
	cm, err := w.hub.CoreV1().ConfigMaps(ns).Get(t.Context(), blocklist, metav1.GetOptions{})
	if err != nil {
		return 0
	}
	return len(cm.Data)
}

func TestRemoveEndsAClustersAccess(t *testing.T) {
	w, r := removal(t, "prod-eu")
	if err := r.Run(t.Context()); err != nil {
		t.Fatalf("%v\n%s", err, &w.out)
	}
	left := w.AgentClusters()
	if len(left["prod"]) != 0 || len(left["prod-eu"]) != 3 {
		t.Errorf("Vault still has %v", left)
	}
	if n := w.blocked(t); n != 2 {
		t.Errorf("%d certificates are blocked, want the 2 of prod", n)
	}
	// One issued after the list was read would stay good.
	calls := w.Calls()
	list := slices.IndexFunc(calls, func(c string) bool { return strings.Contains(c, "pki-agents/certs") })
	for _, gone := range []string{"DELETE sys/auth/jwt-agent-prod", "DELETE pki-agents/roles/prod", "DELETE sys/policies/acl/argocd-agent-prod"} {
		if i := slices.IndexFunc(calls, func(c string) bool { return strings.HasSuffix(c, gone) || c == gone }); i < 0 || i > list {
			t.Errorf("%s: call %d, and the list is call %d of %v", gone, i, list, calls)
		}
	}
	if got := slices.Concat(writes(w.remote.Actions()), writes(w.remDyn.Actions())); len(got) != 0 {
		t.Errorf("it wrote on the cluster: %v", got)
	}
}

func TestRemoveIsNotOverWhileTheHubDeclaresTheCluster(t *testing.T) {
	w, r := removal(t, "prod", "prod-eu")
	err := r.Run(t.Context())
	if err == nil || !strings.Contains(err.Error(), "run this again") {
		t.Errorf("got %v", err)
	}
	if w.blocked(t) != 2 || len(w.AgentClusters()["prod"]) != 0 {
		t.Error("the access is not cut at once")
	}
	if out := w.out.String(); !strings.Contains(out, "spokeClusters") || !strings.Contains(out, "clusters.prod") {
		t.Errorf("it does not say what to delete from Git:\n%s", out)
	}
}

func TestRemoveTwice(t *testing.T) {
	w, r := removal(t, "prod-eu")
	for range 2 {
		w.answer("prod\n")
		r.UI = w.add.UI
		if err := r.Run(t.Context()); err != nil {
			t.Fatalf("%v\n%s", err, &w.out)
		}
	}
	if n := w.blocked(t); n != 2 {
		t.Errorf("%d certificates are blocked, want 2", n)
	}
}

func TestRemoveRefusesANameNothingKnows(t *testing.T) {
	w, r := removal(t, "prod-eu")
	r.Cluster = "prd"
	if err := r.Run(t.Context()); err == nil || !strings.Contains(err.Error(), "prod-eu") {
		t.Errorf("got %v, want an error with the names known", err)
	}
	if w.blocked(t) != 0 || len(w.AgentClusters()) != 2 {
		t.Error("something was removed")
	}
}

func TestRemoveAsksForTheName(t *testing.T) {
	for typed, dryRun := range map[string]bool{"y\n": false, "": true} {
		w, r := removal(t, "prod")
		w.answer(typed)
		r.UI, r.DryRun = w.add.UI, dryRun
		if err := r.Run(t.Context()); (err == nil) != dryRun {
			t.Errorf("--dry-run %v: got %v", dryRun, err)
		}
		if w.blocked(t) != 0 || !slices.Contains(slices.Collect(maps.Keys(w.AgentClusters())), "prod") {
			t.Errorf("--dry-run %v: something was removed", dryRun)
		}
	}
}

func TestRemoveWithoutTheRepository(t *testing.T) {
	w, r := removal(t, "prod-eu")
	r.Repository = nil
	if err := r.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if w.blocked(t) != 2 {
		t.Error("nothing is blocked")
	}
}
