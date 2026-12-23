package rotate

import (
	"context"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/this-is-tobi/ohmlab/cli/internal/agents"
	"github.com/this-is-tobi/ohmlab/cli/internal/agents/agentstest"
	"github.com/this-is-tobi/ohmlab/cli/internal/vault"
)

// fleet is a hub with remote clusters, each behind the context "ctx-<name>".
type fleet struct {
	*cluster
	hub    *dynamicfake.FakeDynamicClient
	kube   map[string]*fake.Clientset
	remote map[string]*dynamicfake.FakeDynamicClient
	// refused makes VSO fail on that cluster.
	refused map[string]error
}

func newFleet(t *testing.T, clusters ...string) *fleet {
	t.Helper()
	f := &fleet{cluster: newCluster(t), kube: map[string]*fake.Clientset{}, remote: map[string]*dynamicfake.FakeDynamicClient{}, refused: map[string]error{}}
	issue := func(name string) (string, error) { return vault.SerialNumber(f.IssueFor(t, name, time.Hour)), nil }
	for _, name := range clusters {
		f.AddAgentCluster(t, name)
		f.kube[name], f.remote[name] = agentstest.Agent(t, func(name string) (string, error) {
			if err := f.refused[name]; err != nil {
				return "", err
			}
			return issue(name)
		}, name)
	}
	f.hub = agentstest.Hub(t, f.cluster.kube, issue, clusters...)
	f.env.Dynamic = f.hub
	f.env.Agents = AgentAccess{Timeout: 200 * time.Millisecond, Connect: func(_ context.Context, name string) (kubernetes.Interface, dynamic.Interface, error) {
		cluster := strings.TrimPrefix(name, "ctx-")
		if f.kube[cluster] == nil {
			return fake.NewClientset(), agentstest.Hub(t, nil, issue), nil
		}
		return f.kube[cluster], f.remote[cluster], nil
	}}
	return f
}

// serials gives the certificates in use for a cluster: the agent's, the hub's.
func (f *fleet) serials(t *testing.T, name string) (agent, hub string) {
	t.Helper()
	agent, err := agents.Serial(t.Context(), f.remote[name], agentstest.AgentNamespace, agents.ClientSecret)
	if err != nil {
		t.Fatal(err)
	}
	if hub, err = agents.Serial(t.Context(), f.hub, agentstest.HubNamespace, "cluster-"+name); err != nil {
		t.Fatal(err)
	}
	return agent, hub
}

// accepted lists the serial numbers of a cluster's certificates the principal
// still takes.
func (f *fleet) accepted(t *testing.T, name string) []string {
	t.Helper()
	blocked := map[string]string{}
	cm, err := f.cluster.kube.CoreV1().ConfigMaps(agentstest.HubNamespace).Get(t.Context(), "argocd-agent-tls-blocklist", metav1.GetOptions{})
	if err == nil {
		blocked = cm.Data
	}
	c, stop, err := Root(t.Context(), f.env)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	certs, err := c.IssuedCertificates(t.Context(), "pki-agents")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, cert := range agents.IssuedTo(certs, name, time.Now()) {
		if _, no := blocked[agents.Fingerprint(cert)]; !no {
			out = append(out, vault.SerialNumber(cert))
		}
	}
	slices.Sort(out)
	return out
}

// written lists what the fleet got but reads.
func (f *fleet) written() []string {
	var out []string
	look := func(where string, actions []k8stesting.Action) {
		for _, a := range actions {
			if verb := a.GetVerb(); verb != "get" && verb != "list" {
				out = append(out, where+": "+verb+" "+a.GetResource().Resource)
			}
		}
	}
	look("hub", append(f.hub.Actions(), f.cluster.kube.Actions()...))
	for _, name := range slices.Sorted(maps.Keys(f.kube)) {
		look(name, append(f.kube[name].Actions(), f.remote[name].Actions()...))
	}
	return out
}

func sorted(s ...string) []string { slices.Sort(s); return s }

func TestAgentCertificatesLeavesOnlyTheTwoNewOnes(t *testing.T) {
	f := newFleet(t, "prod", "prod-eu")
	f.IssueFor(t, "prod", time.Hour) // taken by whoever was there
	agent, hub := f.serials(t, "prod")
	others := f.accepted(t, "prod-eu")
	f.env.Agents.Clusters, f.env.Agents.Contexts = []string{"prod"}, []string{"ctx-prod"}
	if err := AgentCertificates().Run(t.Context(), f.env); err != nil {
		t.Fatal(err)
	}
	newAgent, newHub := f.serials(t, "prod")
	if newAgent == agent || newHub == hub {
		t.Error("a certificate was not replaced")
	}
	if got := f.accepted(t, "prod"); !slices.Equal(got, sorted(newAgent, newHub)) {
		t.Errorf("the principal takes %v, want the two in use, %s and %s", got, newAgent, newHub)
	}
	if got := f.accepted(t, "prod-eu"); !slices.Equal(got, others) {
		t.Errorf("another cluster's certificates changed: %v, want %v", got, others)
	}
}

func TestAgentCertificatesOfEveryCluster(t *testing.T) {
	f := newFleet(t, "prod", "eu")
	f.env.Agents.Contexts = []string{"prod=ctx-prod", "eu=ctx-eu"}
	if err := AgentCertificates().Run(t.Context(), f.env); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"prod", "eu"} {
		agent, hub := f.serials(t, name)
		if got := f.accepted(t, name); !slices.Equal(got, sorted(agent, hub)) {
			t.Errorf("%s: the principal takes %v, want %s and %s", name, got, agent, hub)
		}
	}
}

// signingKey is the serial number of the key the hub signs logins with.
func (f *fleet) signingKey(t *testing.T) string {
	t.Helper()
	s, err := agents.Serial(t.Context(), f.hub, agentstest.HubNamespace, agentstest.SigningKey)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Nothing made with the old certificates may be left. Another key restarts the
// hub's principal, so it changes once, whatever the number of clusters, and once
// nobody can log in again.
func TestAgentCertificatesEndsTheLoginsMadeBefore(t *testing.T) {
	f := newFleet(t, "prod", "eu")
	f.IssueFor(t, "prod", time.Hour)
	f.IssueFor(t, "eu", time.Hour)
	f.env.Agents.Contexts, f.env.Agents.BlockOnly = []string{"eu=ctx-eu"}, true
	good := map[string]int{}
	f.hub.PrependReactor("patch", agentstest.PKISecrets.Resource, func(a k8stesting.Action) (bool, runtime.Object, error) {
		if a.(k8stesting.PatchAction).GetName() == agentstest.SigningKey {
			good["prod"], good["eu"] = len(f.accepted(t, "prod")), len(f.accepted(t, "eu"))
		}
		return false, nil, nil
	})
	if err := AgentCertificates().Run(t.Context(), f.env); err != nil {
		t.Fatal(err)
	}
	if got := f.signingKey(t); got != "key:02" {
		t.Errorf("the signing key is %s, want it replaced once", got)
	}
	if good["prod"] != 1 || good["eu"] != 2 {
		t.Errorf("certificates still good when the key changed: %v, want the hub's of prod, and the two new ones of eu", good)
	}
}

func TestAClusterIsNotDoneWhileItsLoginsMayBeLeft(t *testing.T) {
	f := newFleet(t, "prod")
	f.hub.PrependReactor("patch", agentstest.PKISecrets.Resource, func(a k8stesting.Action) (bool, runtime.Object, error) {
		if a.(k8stesting.PatchAction).GetName() == agentstest.SigningKey {
			return true, nil, errors.New("the API is away")
		}
		return false, nil, nil
	})
	f.env.Agents.Contexts = []string{"ctx-prod"}
	j := &Journal{Requested: []string{"agent-certificates"}, Clusters: []string{"prod"}}
	err := Run(t.Context(), f.env, []Item{AgentCertificates()}, j, filepath.Join(t.TempDir(), "rotate.json"))
	if err == nil || !strings.Contains(err.Error(), "the API is away") || !strings.Contains(err.Error(), "logged in") {
		t.Errorf("got %v", err)
	}
	if !slices.Equal(j.Clusters, []string{"prod"}) {
		t.Errorf("journal %+v: want prod left", j)
	}
}

func TestAKeyIsNotReplacedWhenNoClusterWasDone(t *testing.T) {
	f := newFleet(t, "prod")
	f.refused["prod"] = errors.New("Vault is sealed")
	f.env.Agents.Contexts = []string{"ctx-prod"}
	if err := AgentCertificates().Run(t.Context(), f.env); err == nil {
		t.Fatal("no error")
	}
	if got := f.signingKey(t); got != "key:01" {
		t.Errorf("the principal was restarted for nothing: the key is %s", got)
	}
}

func TestAgentCertificatesRefusesBeforeItWrites(t *testing.T) {
	for name, tc := range map[string]struct {
		clusters, contexts []string
		want               []string
	}{
		"no context":             {want: []string{"--cluster-context", "eu", "prod", "--block-only"}},
		"one context for two":    {contexts: []string{"ctx-prod"}, want: []string{"say whose it is", "<cluster>=<context>"}},
		"one of two":             {contexts: []string{"prod=ctx-prod"}, want: []string{"--cluster-context", "eu"}},
		"another cluster's":      {clusters: []string{"prod"}, contexts: []string{"ctx-eu"}, want: []string{"ctx-eu", "is eu"}},
		"the hub's own":          {clusters: []string{"prod"}, contexts: []string{"hub"}, want: []string{"hub", "no agent runs there"}},
		"a cluster nobody knows": {clusters: []string{"prd"}, contexts: []string{"ctx-prod"}, want: []string{"prd", "eu, prod"}},
		"a context nobody asked": {clusters: []string{"prod"}, contexts: []string{"prod=ctx-prod", "eu=ctx-eu"}, want: []string{"eu"}},
		"two for one":            {clusters: []string{"prod"}, contexts: []string{"prod=ctx-prod", "prod=ctx-eu"}, want: []string{"prod"}},
		"an empty context":       {clusters: []string{"prod"}, contexts: []string{"prod="}, want: []string{"prod="}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFleet(t, "prod", "eu")
			f.env.Agents.Clusters, f.env.Agents.Contexts = tc.clusters, tc.contexts
			_, described := AgentCertificates().Describe(t.Context(), f.env)
			for what, err := range map[string]error{"the plan": described, "the run": AgentCertificates().Run(t.Context(), f.env)} {
				if err == nil {
					t.Errorf("%s: no error", what)
					continue
				}
				for _, want := range tc.want {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("%s: %v, want it to say %q", what, err, want)
					}
				}
			}
			if got := f.written(); len(got) > 0 {
				t.Errorf("something was written: %v", got)
			}
		})
	}
}

// Two hubs can each have a cluster called prod. The other one's agent would
// look fine, while this hub's own is cut off.
func TestAnotherHubsClusterOfThatNameIsRefused(t *testing.T) {
	f := newFleet(t, "prod")
	kube, dyn := agentstest.Agent(t, func(string) (string, error) { return "99:99", nil }, "prod")
	f.kube["other"], f.remote["other"] = kube, dyn
	f.env.Agents.Contexts = []string{"ctx-other"}
	_, described := AgentCertificates().Describe(t.Context(), f.env)
	for what, err := range map[string]error{"the plan": described, "the run": AgentCertificates().Run(t.Context(), f.env)} {
		if err == nil || !strings.Contains(err.Error(), "ctx-other") || !strings.Contains(err.Error(), "another hub") || !strings.Contains(err.Error(), "ohmlab cluster add prod") {
			t.Errorf("%s: got %v", what, err)
		}
	}
	if got := f.written(); len(got) > 0 {
		t.Errorf("something was written: %v", got)
	}
}

// VSO renews by itself too, and may do so while the run looks at Vault.
func TestACertificateRenewedMeanwhileIsNotBlocked(t *testing.T) {
	for name, blockOnly := range map[string]bool{"with its context": false, "from the hub alone": true} {
		t.Run(name, func(t *testing.T) {
			f := newFleet(t, "prod")
			f.env.Agents.BlockOnly = blockOnly
			if !blockOnly {
				f.env.Agents.Contexts = []string{"ctx-prod"}
			}
			open := f.env.Vault
			f.env.Vault = func(ctx context.Context, token string) (*vault.Client, func(), error) {
				c, stop, err := open(ctx, token)
				renew := func(dyn dynamic.Interface, namespace, name string) {
					if _, err := dyn.Resource(agentstest.PKISecrets).Namespace(namespace).Patch(ctx, name, types.MergePatchType, []byte("{}"), metav1.PatchOptions{}); err != nil {
						t.Error(err)
					}
				}
				renew(f.hub, agentstest.HubNamespace, "cluster-prod")
				renew(f.remote["prod"], agentstest.AgentNamespace, agents.ClientSecret)
				return c, stop, err
			}
			if err := AgentCertificates().Run(t.Context(), f.env); err != nil {
				t.Fatal(err)
			}
			f.env.Vault = open
			agent, hub := f.serials(t, "prod")
			accepted := f.accepted(t, "prod")
			if !slices.Contains(accepted, hub) {
				t.Error("the hub's own certificate is blocked")
			}
			if slices.Contains(accepted, agent) == blockOnly {
				t.Errorf("the agent's certificate accepted: %t", !blockOnly)
			}
		})
	}
}

func TestAHalfDoneRenewalSaysWhichHalf(t *testing.T) {
	f := newFleet(t, "prod")
	f.hub.PrependReactor("patch", agentstest.PKISecrets.Resource, func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("the API is away")
	})
	f.env.Agents.Contexts = []string{"ctx-prod"}
	err := AgentCertificates().Run(t.Context(), f.env)
	if err == nil || strings.Contains(err.Error(), "were not replaced") || !strings.Contains(err.Error(), "The agent has a new certificate, the hub does not") {
		t.Errorf("got %v", err)
	}
}

func TestAgentCertificatesDescribesWithoutChanging(t *testing.T) {
	f := newFleet(t, "prod")
	f.env.Agents.Contexts = []string{"ctx-prod"}
	steps, err := AgentCertificates().Describe(t.Context(), f.env)
	if err != nil || len(steps) != 2 || !strings.Contains(steps[0], "prod") || !strings.Contains(steps[0], "ctx-prod") || !strings.Contains(steps[1], "restarts") {
		t.Errorf("got %q and %v", steps, err)
	}
	if got := f.written(); len(got) > 0 {
		t.Errorf("the plan wrote: %v", got)
	}
}

func TestAHubWithoutAgentsHasNothingToReplace(t *testing.T) {
	f := newFleet(t)
	steps, err := AgentCertificates().Describe(t.Context(), f.env)
	if err != nil || len(steps) != 1 || steps[0] != "nothing: no remote cluster goes through an agent" {
		t.Errorf("got %q and %v", steps, err)
	}
	if err := AgentCertificates().Run(t.Context(), f.env); err != nil {
		t.Error(err)
	}
	if calls := f.Calls(); len(calls) > 0 {
		t.Errorf("Vault was asked: %v", calls)
	}
}

// Nothing is given to the cluster then, so the hub keeps its own certificate
// and refuses the rest.
func TestBlockOnlyCutsAClusterOffFromTheHub(t *testing.T) {
	f := newFleet(t, "prod", "eu")
	f.env.Agents.Contexts, f.env.Agents.BlockOnly = []string{"eu=ctx-eu"}, true
	_, hub := f.serials(t, "prod")
	f.remote["prod"].ClearActions()
	if err := AgentCertificates().Run(t.Context(), f.env); err != nil {
		t.Fatal(err)
	}
	if got := f.accepted(t, "prod"); !slices.Equal(got, []string{hub}) {
		t.Errorf("the principal takes %v of prod, want the hub's own, %s", got, hub)
	}
	if n := len(f.kube["prod"].Actions()) + len(f.remote["prod"].Actions()); n > 0 {
		t.Errorf("the cluster got %d calls", n)
	}
	if !strings.Contains(f.out.String(), "ohmlab cluster remove prod") {
		t.Errorf("it does not say how to cut it off for good:\n%s", f.out)
	}
	agent, hub := f.serials(t, "eu")
	if got := f.accepted(t, "eu"); !slices.Equal(got, sorted(agent, hub)) {
		t.Errorf("the principal takes %v of eu, which has a context: want %s and %s", got, agent, hub)
	}
}

// Its agent still uses the old one: blocking it would cut the cluster off
// without anybody asking for it.
func TestACertificateThatIsNotReplacedIsNotBlocked(t *testing.T) {
	f := newFleet(t, "prod")
	before := f.accepted(t, "prod")
	f.refused["prod"] = errors.New("Vault is sealed")
	f.env.Agents.Contexts = []string{"ctx-prod"}
	err := AgentCertificates().Run(t.Context(), f.env)
	if err == nil {
		t.Fatal("no error")
	}
	for _, want := range []string{"prod", "Vault is sealed", "ohmlab rotate agent-certificates --cluster prod --block-only"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%v, want it to say %q", err, want)
		}
	}
	for _, serial := range before {
		if !slices.Contains(f.accepted(t, "prod"), serial) {
			t.Errorf("%s was blocked", serial)
		}
	}
}

func TestAnAgentThatDoesNotComeBackIsAnError(t *testing.T) {
	f := newFleet(t, "prod")
	pods := f.kube["prod"].CoreV1().Pods(agentstest.AgentNamespace)
	p, err := pods.Get(t.Context(), "argocd-agent-agent-1", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	p.Status.Conditions[0].Status = corev1.ConditionFalse
	if _, err := pods.UpdateStatus(t.Context(), p, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	f.env.Agents.Contexts = []string{"ctx-prod"}
	err = AgentCertificates().Run(t.Context(), f.env)
	if err == nil || !strings.Contains(err.Error(), "does not reach the hub") || !strings.Contains(err.Error(), "ohmlab cluster add prod") {
		t.Errorf("got %v", err)
	}
}

func TestAClusterThatIsAwayDoesNotHoldBackTheOthers(t *testing.T) {
	f := newFleet(t, "a", "b", "c")
	f.refused["b"] = errors.New("Vault is sealed")
	f.env.Agents.Contexts = []string{"a=ctx-a", "b=ctx-b", "c=ctx-c"}
	path := filepath.Join(t.TempDir(), "rotate.json")
	j := &Journal{Requested: []string{"agent-certificates"}, Clusters: []string{"a", "b", "c"}}
	if err := Run(t.Context(), f.env, []Item{AgentCertificates()}, j, path); err == nil || !strings.Contains(err.Error(), "b: ") {
		t.Errorf("got %v, want b's", err)
	}
	saved, err := LoadJournal(path)
	if err != nil || !slices.Equal(saved.Clusters, []string{"b"}) || !slices.Equal(saved.Left(), []string{"agent-certificates"}) {
		t.Errorf("journal %+v, %v: want b left", saved, err)
	}

	delete(f.refused, "b")
	done, _ := f.serials(t, "a")
	f.env.Agents.Clusters = saved.Clusters
	f.env.Agents.Contexts = []string{"ctx-b"}
	if err := Run(t.Context(), f.env, []Item{AgentCertificates()}, saved, path); err != nil {
		t.Fatal(err)
	}
	if again, _ := f.serials(t, "a"); again != done {
		t.Error("a cluster that was done was done again")
	}
	if len(saved.Left()) != 0 || len(saved.Clusters) != 0 {
		t.Errorf("journal %+v: want nothing left", saved)
	}
}

// Half of what a run was asked for must not count as all of it.
func TestARunOnOneClusterLeavesTheOthersToDo(t *testing.T) {
	f := newFleet(t, "a", "b")
	j := &Journal{Requested: []string{"agent-certificates"}, Clusters: []string{"a", "b"}}
	f.env.Agents.Clusters, f.env.Agents.Contexts = []string{"a"}, []string{"ctx-a"}
	if err := Run(t.Context(), f.env, []Item{AgentCertificates()}, j, filepath.Join(t.TempDir(), "rotate.json")); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(j.Clusters, []string{"b"}) || !slices.Equal(j.Left(), []string{"agent-certificates"}) {
		t.Errorf("journal %+v: want b left", j)
	}
}

func TestReachOnAHubWithAgents(t *testing.T) {
	for leaked, want := range map[string]struct {
		items []string
		left  []string
	}{
		"cloud-key":  {items: []string{"cloud-key"}},
		"vault-root": {items: []string{"vault-root", "agent-certificates"}, left: []string{"every value stored in Vault", "the CA of the remote clusters' agents"}},
		"bundle": {items: []string{"cloud-key", "vault-root", "unseal-keys", "agent-certificates", "k3s-token", "replica-passwords"},
			left: []string{"every Kubernetes Secret and the cluster CA", "the CA of the remote clusters' agents"}},
		"remote-cluster": {items: []string{"agent-certificates"}, left: []string{"ohmlab cluster remove", "secret", "repositor"}},
	} {
		names, left, err := Reach(leaked, true)
		if err != nil {
			t.Errorf("%s: %v", leaked, err)
		}
		items, err := Pick(names)
		if err != nil || !slices.Equal(namesOf(items), want.items) {
			t.Errorf("%s rotates %v, %v, want %v", leaked, namesOf(items), err, want.items)
		}
		if len(left) != len(want.left) {
			t.Errorf("%s leaves %q, want %d things", leaked, left, len(want.left))
			continue
		}
		for i, word := range want.left {
			if !strings.Contains(left[i], word) {
				t.Errorf("%s leaves %q, want it to say %q", leaked, left[i], word)
			}
		}
	}
}
