package rotate

import (
	"context"
	"errors"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"

	"github.com/this-is-tobi/ohmlab/cli/internal/agents/agentstest"
	"github.com/this-is-tobi/ohmlab/cli/internal/rotate"
	"github.com/this-is-tobi/ohmlab/cli/internal/ui"
	"github.com/this-is-tobi/ohmlab/cli/internal/vault"
)

// withAgents makes the bench the hub of clusters, each behind the context
// "ctx-<name>". The agent of one in away cannot get a certificate.
func (b *bench) withAgents(t *testing.T, away map[string]bool, clusters ...string) {
	t.Helper()
	issue := func(name string) (string, error) { return vault.SerialNumber(b.IssueFor(t, name, time.Hour)), nil }
	type api struct {
		kube kubernetes.Interface
		dyn  dynamic.Interface
	}
	apis := map[string]api{}
	for _, name := range clusters {
		b.AddAgentCluster(t, name)
		kube, dyn := agentstest.Agent(t, func(name string) (string, error) {
			if away[name] {
				return "", errors.New("Vault is sealed")
			}
			return issue(name)
		}, name)
		apis["ctx-"+name] = api{kube, dyn}
	}
	b.env.Dynamic = agentstest.Hub(t, b.kube, issue, clusters...)
	b.env.Agents = rotate.AgentAccess{Timeout: 200 * time.Millisecond, Connect: func(_ context.Context, name string) (kubernetes.Interface, dynamic.Interface, error) {
		a, ok := apis[name]
		if !ok {
			return nil, nil, errors.New("no context " + name)
		}
		return a.kube, a.dyn, nil
	}}
}

func (b *bench) blocked(t *testing.T) int {
	t.Helper()
	cm, err := b.kube.CoreV1().ConfigMaps(agentstest.HubNamespace).Get(t.Context(), "argocd-agent-tls-blocklist", metav1.GetOptions{})
	if err != nil {
		return 0
	}
	return len(cm.Data)
}

func (b *bench) journalLeft() bool {
	_, err := os.Stat(b.file("journal.json"))
	return err == nil
}

func TestAgentCertificatesNeedNoBundle(t *testing.T) {
	b := newBench(t)
	b.withAgents(t, nil, "prod")
	if err := b.run(t, options{items: []string{"agent-certificates"}, contexts: []string{"ctx-prod"}}); err != nil {
		t.Fatal(err)
	}
	if b.blocked(t) != 2 {
		t.Errorf("%d certificates blocked, want the two replaced", b.blocked(t))
	}
	if b.journalLeft() {
		t.Error("the journal of a finished run is left")
	}
	if strings.Contains(b.out.String(), "undle") {
		t.Errorf("a bundle is spoken of:\n%s", b.out.String())
	}

	b.answer(ui.Human, "rotate\n")
	if err := b.run(t, options{items: []string{"agent-certificates"}, contexts: []string{"ctx-prod"}, bundle: b.file("new.yaml")}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(b.file("new.yaml")); err == nil {
		t.Error("a bundle was written, and nothing in it changed")
	}
}

func TestTheAgentFlagsAreRefusedWithoutTheItem(t *testing.T) {
	for name, o := range map[string]options{
		"--cluster":         {items: []string{"vault-root"}, clusters: []string{"prod"}},
		"--cluster-context": {items: []string{"vault-root"}, contexts: []string{"ctx-prod"}},
		"--block-only":      {exposed: "cloud-key", blockOnly: true},
	} {
		b := newBench(t)
		b.withAgents(t, nil, "prod")
		o.noK3s, o.bundle = true, b.file("new.yaml")
		if err := b.run(t, o); err == nil || !strings.Contains(err.Error(), "agent-certificates") {
			t.Errorf("%s: got %v", name, err)
		}
		b.untouched(t)
	}
}

func TestALeakOnAHubWithAgents(t *testing.T) {
	b := newBench(t)
	b.withAgents(t, nil, "prod")
	err := b.run(t, options{exposed: "vault-root", contexts: []string{"ctx-prod"}, noK3s: true, bundle: b.file("new.yaml")})
	if err == nil || !strings.Contains(err.Error(), "still exposed") {
		t.Errorf("got %v", err)
	}
	if b.ValidToken(b.RootToken) || b.blocked(t) != 2 {
		t.Errorf("the root token and the certificates were not all replaced (%d blocked)", b.blocked(t))
	}
	if !strings.Contains(b.out.String(), "the CA of the remote clusters' agents") {
		t.Errorf("the agents' CA is not listed as left:\n%s", b.out.String())
	}

	// The clusters may be out of reach: what does not need them goes first.
	b = newBench(t)
	b.withAgents(t, nil, "prod")
	err = b.run(t, options{exposed: "vault-root", noK3s: true, bundle: b.file("new.yaml")})
	if err == nil || !strings.Contains(err.Error(), "--cluster-context") || !strings.Contains(err.Error(), "ohmlab rotate vault-root") {
		t.Errorf("got %v, want the flag and how to do the rest", err)
	}
	b.untouched(t)
}

// Killed right after its last cluster, a run has nothing more to do, and no
// bundle to ask for.
func TestResumingARunOnAgentsThatIsOver(t *testing.T) {
	b := newBench(t)
	b.withAgents(t, nil, "prod")
	j := rotate.Journal{Started: time.Now(), Done: []string{"agent-certificates"}, Requested: []string{"agent-certificates"}}
	if err := j.Save(b.file("journal.json")); err != nil {
		t.Fatal(err)
	}
	if err := b.run(t, options{resume: true}); err != nil {
		t.Error(err)
	}
	if b.journalLeft() || b.blocked(t) != 0 {
		t.Errorf("journal left: %t, %d certificates blocked", b.journalLeft(), b.blocked(t))
	}
}

// Neither the plan nor what is left speaks of agents there.
func TestALeakOnAClusterWithoutAgents(t *testing.T) {
	b := newBench(t)
	if err := b.run(t, options{exposed: "bundle", noK3s: true, bundle: b.file("new.yaml")}); err == nil || !strings.Contains(err.Error(), "still exposed") {
		t.Errorf("got %v", err)
	}
	if strings.Contains(b.out.String(), "agent") {
		t.Errorf("agents are spoken of:\n%s", b.out.String())
	}
}

func TestResumeDoesTheClustersThatAreLeft(t *testing.T) {
	b := newBench(t)
	away := map[string]bool{}
	b.withAgents(t, away, "a", "b")
	away["b"] = true
	contexts := []string{"a=ctx-a", "b=ctx-b"}
	err := b.run(t, options{items: []string{"agent-certificates"}, contexts: contexts})
	if err == nil || !strings.Contains(err.Error(), "ohmlab rotate --resume --cluster-context") || strings.Contains(err.Error(), "--bundle") {
		t.Fatalf("got %v, want how to finish, without a bundle", err)
	}
	if b.blocked(t) != 2 {
		t.Errorf("%d certificates blocked, want the two of a", b.blocked(t))
	}

	delete(away, "b")
	b.answer(ui.Human, "rotate\n")
	b.out.Reset()
	if err := b.run(t, options{resume: true, contexts: []string{"ctx-b"}}); err != nil {
		t.Fatal(err)
	}
	if b.blocked(t) != 4 {
		t.Errorf("%d certificates blocked, want those of a and b", b.blocked(t))
	}
	if b.journalLeft() {
		t.Error("the journal of a finished run is left")
	}
}

// A cluster done apart from the rest leaves the rest to do.
func TestOneClusterDoesNotFinishARunOnAll(t *testing.T) {
	b := newBench(t)
	b.withAgents(t, nil, "a", "b")
	j := rotate.Journal{Started: time.Now()}
	j.Add([]string{"agent-certificates"}, "")
	j.AddClusters([]string{"a", "b"})
	if err := j.Save(b.file("journal.json")); err != nil {
		t.Fatal(err)
	}
	err := b.run(t, options{items: []string{"agent-certificates"}, clusters: []string{"a"}, contexts: []string{"ctx-a"}})
	if err == nil || !strings.Contains(err.Error(), "agent-certificates (b)") {
		t.Errorf("got %v, want b left", err)
	}
	left, err := rotate.LoadJournal(b.file("journal.json"))
	if err != nil || left == nil || !slices.Equal(left.Clusters, []string{"b"}) {
		t.Errorf("journal %+v, %v", left, err)
	}
}

// Deleted from Git meanwhile, it cannot be done, and must not block the rest.
func TestAClusterTheHubNoLongerDeclaresIsLeftOut(t *testing.T) {
	b := newBench(t)
	b.withAgents(t, nil, "a")
	j := rotate.Journal{Started: time.Now()}
	j.Add([]string{"agent-certificates"}, "")
	j.AddClusters([]string{"a", "gone"})
	if err := j.Save(b.file("journal.json")); err != nil {
		t.Fatal(err)
	}
	if err := b.run(t, options{resume: true, contexts: []string{"ctx-a"}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.out.String(), "ohmlab cluster remove gone") {
		t.Errorf("it does not say how gone is cut off:\n%s", b.out.String())
	}
}

// "None left" must not be read as "all of them".
func TestResumingWhenTheLastClusterLeftGit(t *testing.T) {
	b := newBench(t)
	b.withAgents(t, nil, "a", "b")
	j := rotate.Journal{Started: time.Now()}
	j.Add([]string{"agent-certificates"}, "")
	j.AddClusters([]string{"gone"})
	if err := j.Save(b.file("journal.json")); err != nil {
		t.Fatal(err)
	}
	if err := b.run(t, options{resume: true}); err != nil {
		t.Error(err)
	}
	if b.journalLeft() || b.blocked(t) != 0 {
		t.Errorf("journal left: %t, %d certificates blocked", b.journalLeft(), b.blocked(t))
	}
}

// The bundle another run owes is not this one's to ask for, nor to forget.
func TestABundleOwedStaysOwed(t *testing.T) {
	b := newBench(t)
	b.withAgents(t, nil, "prod")
	j := rotate.Journal{Started: time.Now(), Owed: true}
	j.Add([]string{"vault-root"}, "")
	j.Done = []string{"vault-root"}
	if err := j.Save(b.file("journal.json")); err != nil {
		t.Fatal(err)
	}
	err := b.run(t, options{items: []string{"agent-certificates"}, contexts: []string{"ctx-prod"}})
	if err == nil || !strings.Contains(err.Error(), "ohmlab rotate --resume --bundle") {
		t.Errorf("got %v, want the bundle still to write", err)
	}
	if b.blocked(t) != 2 {
		t.Error("the certificates were not replaced")
	}
	left, err := rotate.LoadJournal(b.file("journal.json"))
	if err != nil || left == nil || !left.Owed || len(left.Left()) != 0 {
		t.Errorf("journal %+v, %v", left, err)
	}
}

func TestAnAgentThatIsAwayDoesNotHoldBackTheNodes(t *testing.T) {
	if got := theRest([]string{"agent-certificates", "k3s-token"}); !strings.Contains(got, "ohmlab rotate k3s-token --bundle") {
		t.Errorf("got %q", got)
	}
	if got := theRest([]string{"cloud-key", "agent-certificates"}); !strings.Contains(got, "ohmlab rotate agent-certificates") || strings.Contains(got, "--bundle") {
		t.Errorf("got %q", got)
	}
}

// Vault out of reach is found before the first certificate changes.
func TestAgentCertificatesNeedTheHubsVault(t *testing.T) {
	b := newBench(t)
	b.withAgents(t, nil, "prod")
	b.Fail("auth/token/lookup-self", http.StatusServiceUnavailable)
	if err := b.run(t, options{items: []string{"agent-certificates"}, contexts: []string{"ctx-prod"}}); err == nil {
		t.Error("no error")
	}
	b.untouched(t)
}
