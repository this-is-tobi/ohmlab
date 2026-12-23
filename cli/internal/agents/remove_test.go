package agents

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	k8stesting "k8s.io/client-go/testing"

	"github.com/this-is-tobi/ohmlab/cli/internal/agents/agentstest"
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
	w.hubDyn = dynamicWith(objs...)
	agentstest.Principal(t, w.hub, w.hubDyn, ns)
	w.add.Hub.Dynamic = w.hubDyn
	w.answer("prod\n")
	return w, Remove{Cluster: "prod", Hub: w.add.Hub, Repository: &w.add.Repository, UI: w.add.UI, Now: time.Now, Timeout: 200 * time.Millisecond,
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

// signingKey is the serial number of the key the hub signs logins with.
func (w *world) signingKey(t *testing.T) string {
	t.Helper()
	s, err := Serial(t.Context(), w.hubDyn, ns, agentstest.SigningKey)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Nothing made with the old certificates may be left.
func TestRemoveEndsTheLoginsMadeBefore(t *testing.T) {
	w, r := removal(t, "prod-eu")
	blockedFirst := false
	w.hubDyn.PrependReactor("patch", pkiSecrets.Resource, func(k8stesting.Action) (bool, runtime.Object, error) {
		blockedFirst = w.blocked(t) == 2
		return false, nil, nil
	})
	if err := r.Run(t.Context()); err != nil {
		t.Fatalf("%v\n%s", err, &w.out)
	}
	if got := w.signingKey(t); got != "key:02" {
		t.Errorf("the signing key is still %s", got)
	}
	if !blockedFirst {
		t.Error("the key changed before the certificates were blocked: they could log in again")
	}
}

func TestRemoveSaysWhenLoginsMayBeLeft(t *testing.T) {
	w, r := removal(t, "prod-eu")
	w.hubDyn.PrependReactor("patch", pkiSecrets.Resource, func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("the API is away")
	})
	err := r.Run(t.Context())
	if err == nil || !strings.Contains(err.Error(), "the API is away") || !strings.Contains(err.Error(), "run this again") {
		t.Errorf("got %v", err)
	}
}

func TestRemoveOnAHubWithoutAPrincipal(t *testing.T) {
	w, r := removal(t, "prod-eu")
	w.hubDyn = dynamicWith(clusterSecret("prod-eu"))
	r.Hub.Dynamic = w.hubDyn
	if err := r.Run(t.Context()); err != nil {
		t.Fatalf("%v\n%s", err, &w.out)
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

// Its instances' apps log in on their own, and read their secrets.
func TestRemoveEndsTheLoginsOfItsInstances(t *testing.T) {
	w, r := removal(t, "prod-eu")
	repository := complete(pemKey(t, newKey(t)))
	repository["hub/values/core/vault-operator.yaml"] = "vault: {externalConfig: {spokeClusters: [" +
		"{name: prod, agent: true, instances: [{name: eu}, {name: moved}]}, {name: prod-eu, agent: true, instances: [{name: moved}, {name: us}]}]}}\n"
	read := read(t, repository, "prod")
	r.Repository = &read
	for _, login := range []string{"jwt-eu", "jwt-moved", "jwt-us", "jwt-old"} {
		w.AcceptJWT(login, "x")
	}
	if err := r.Run(t.Context()); err != nil {
		t.Fatalf("%v\n%s", err, &w.out)
	}
	left := w.AgentClusters()
	if left["jwt-eu"] != nil {
		t.Error("the login of its instance still works")
	}
	for _, other := range []string{"jwt-moved", "jwt-us", "jwt-old"} {
		if left[other] == nil {
			t.Errorf("%s, not this cluster's or not surely, is gone", other)
		}
	}
	out := w.out.String()
	for _, want := range []string{"jwt-eu", "vault auth disable jwt-old", "repositories"} {
		if !strings.Contains(out, want) {
			t.Errorf("it does not say %q:\n%s", want, out)
		}
	}
	for _, no := range []string{"jwt-us", "jwt-moved", "disable jwt-agent-", "no access left"} {
		if strings.Contains(out, no) {
			t.Errorf("it says %q:\n%s", no, out)
		}
	}
}

// A cluster that went back to a fixed token has no agent any more, and its
// instances still read their secrets.
func TestRemoveKeepsTheLoginsOfAClusterThatOnlyLeftItsAgent(t *testing.T) {
	w, r := removal(t, "prod-eu")
	repository := complete(pemKey(t, newKey(t)))
	repository["hub/values/core/vault-operator.yaml"] = "vault: {externalConfig: {spokeClusters: [{name: prod, instances: [{name: eu}]}]}}\n"
	repository["hub/values/core/ohmlab.yaml"] = "agentPrincipal: {enabled: true, host: agents.example.com}\nclusters: {prod: {server: 'https://prod.example.com:6443'}}\n"
	read := read(t, repository, "prod")
	r.Repository = &read
	w.AcceptJWT("jwt-eu", "x")
	if err := r.Run(t.Context()); err != nil {
		t.Fatalf("%v\n%s", err, &w.out)
	}
	left := w.AgentClusters()
	if left["jwt-eu"] == nil {
		t.Error("the login of its instance is gone")
	}
	if left["jwt-agent-prod"] != nil {
		t.Error("its agent's login still works")
	}
	out := w.out.String()
	if want := "keep their logins: jwt-eu"; !strings.Contains(out, want) {
		t.Errorf("it does not say %q:\n%s", want, out)
	}
	for _, no := range []string{"auth disable jwt-eu", "clusters.prod", "its entry of"} {
		if strings.Contains(out, no) {
			t.Errorf("it says %q:\n%s", no, out)
		}
	}
}

func TestRemoveWithoutTheRepositoryNamesTheOtherLogins(t *testing.T) {
	w, r := removal(t, "prod-eu")
	r.Repository = nil
	w.AcceptJWT("jwt-eu", "x")
	if err := r.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if w.AgentClusters()["jwt-eu"] == nil || !strings.Contains(w.out.String(), "vault auth disable jwt-eu") {
		t.Errorf("the login is gone, or not named:\n%s", &w.out)
	}
}
