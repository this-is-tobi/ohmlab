package rotate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/this-is-tobi/ohmlab/cli/internal/config"
	"github.com/this-is-tobi/ohmlab/cli/internal/rotate"
	"github.com/this-is-tobi/ohmlab/cli/internal/runner"
	"github.com/this-is-tobi/ohmlab/cli/internal/runner/runnertest"
	"github.com/this-is-tobi/ohmlab/cli/internal/ui"
)

const clusterCA = "-----BEGIN CERTIFICATE-----\nbGFi\n-----END CERTIFICATE-----\n"

func k3sToken(password string) string {
	sum := sha256.Sum256([]byte(clusterCA))
	return "K10" + hex.EncodeToString(sum[:]) + "::server:" + password
}

// k3sBench is a bench on k3s, with a workspace and an ansible-playbook that
// gives the nodes the token two.
type k3sBench struct {
	*bench
	ansible   *runnertest.Fake
	settings  config.Settings
	tokenFile string
	getenv    map[string]string
}

func newK3sBench(t *testing.T) *k3sBench {
	t.Helper()
	b := &k3sBench{bench: newBench(t), ansible: &runnertest.Fake{}, getenv: map[string]string{}}
	ws, product := b.file("lab"), b.file("ohmlab")
	b.settings = config.Settings{Product: product, Inventory: filepath.Join(ws, "ansible", "inventory"), VaultPasswordFile: filepath.Join(ws, "ansible", ".vault_password")}
	b.tokenFile = filepath.Join(b.settings.Inventory, "group_vars", ".k3sToken")
	for path, content := range map[string]string{
		b.tokenFile:                  k3sToken("one") + "\n",
		b.settings.VaultPasswordFile: "x\n",
		filepath.Join(product, "ansible", "ansible.cfg"): "[defaults]\n",
		filepath.Join(product, "ansible", "install.yml"): "- hosts: k3s\n  tags: [k3s-rotate-token, never]\n",
	} {
		b.write(t, path, content)
	}
	for _, o := range []any{
		&corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "a"}, Status: corev1.NodeStatus{NodeInfo: corev1.NodeSystemInfo{KubeletVersion: "v1.36.7+k3s1"}}},
		&corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Namespace: "kube-system", Name: "kube-root-ca.crt"}, Data: map[string]string{"ca.crt": clusterCA}},
	} {
		var err error
		switch o := o.(type) {
		case *corev1.Node:
			err = b.kube.Tracker().Add(o)
		case *corev1.ConfigMap:
			err = b.kube.Tracker().Add(o)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	b.ansible.Handle = func(runner.Cmd) error { return os.WriteFile(b.tokenFile, []byte(k3sToken("two")), 0o600) }
	b.ready()
	return b
}

func (b *k3sBench) write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// ready has an operator who agrees, and nodes reached as the command does.
func (b *k3sBench) ready() {
	b.answer(ui.Human, "rotate\n")
	b.env.Nodes = nodes(b.ansible, b.env.UI, &b.out, &b.out, b.settings, func(k string) string { return b.getenv[k] }, true)
}

func TestTheK3sTokenIsReplacedByThePlaybook(t *testing.T) {
	b := newK3sBench(t)
	want := "ANSIBLE_CONFIG=" + b.settings.Product + "/ansible/ansible.cfg ANSIBLE_VAULT_PASSWORD_FILE=" + b.settings.VaultPasswordFile +
		" ANSIBLE_NOCOLOR=1 ansible-playbook " + b.settings.Product + "/ansible/install.yml -i " + b.settings.Inventory + " --tags k3s-rotate-token"

	if err := b.run(t, options{items: []string{"k3s-token"}, dryRun: true}); err != nil {
		t.Fatal(err)
	}
	b.untouched(t)
	if len(b.ansible.Calls) != 0 || !strings.Contains(b.out.String(), want) {
		t.Errorf("a dry run ran %v, and must print %s:\n%s", b.ansible.Calls, want, b.out.String())
	}

	// The inventory's token file is the one the bundle needs: no flag for it.
	if err := b.run(t, options{items: []string{"k3s-token"}, bundle: b.file("new.yaml")}); err != nil {
		t.Fatal(err)
	}
	if len(b.ansible.Calls) != 1 || b.ansible.Calls[0].String() != want {
		t.Errorf("ran  %v\nwant %s", b.ansible.Calls, want)
	}
	got := b.bundle(t, "new.yaml").K3s
	if got == nil || got.Token != k3sToken("two") {
		t.Fatal("the bundle does not hold the new token")
	}
	if len(got.PreviousTokens) != 1 || got.PreviousTokens[0].Token != k3sToken("one") {
		t.Error("the bundle does not hold the token older snapshots need")
	}
	if strings.Contains(b.out.String(), "::server:") {
		t.Error("a token is printed")
	}
	if _, err := os.Stat(b.file("journal.json")); err == nil {
		t.Error("the journal of a run that is over is still there")
	}
}

func TestTheReplacedTokenIsInTheBundleEvenWhenALaterItemFails(t *testing.T) {
	b := newK3sBench(t)
	b.ansible.Handle = func(runner.Cmd) error {
		return errors.Join(os.WriteFile(b.tokenFile, []byte(k3sToken("two")), 0o600), errors.New("a1 did not come back"))
	}
	err := b.run(t, options{items: []string{"k3s-token", "replica-passwords"}, bundle: b.file("new.yaml")})
	if err == nil || !strings.Contains(err.Error(), "a1 did not come back") || !strings.Contains(err.Error(), "ohmlab rotate replica-passwords") {
		t.Errorf("error %v, want the play's and how to do the rest", err)
	}
	got := b.bundle(t, "new.yaml").K3s
	if got.Token != k3sToken("two") || len(got.PreviousTokens) != 1 || got.PreviousTokens[0].Token != k3sToken("one") {
		t.Error("the bundle must hold both tokens")
	}
}

func TestK3sTokenIsRefusedBeforeAnythingChanges(t *testing.T) {
	for name, tt := range map[string]struct {
		o    options
		edit func(t *testing.T, b *k3sBench)
		want string
	}{
		"--no-k3s":           {o: options{noK3s: true}, want: "the bundle has to hold"},
		"another token file": {o: options{k3sTokenFile: "elsewhere"}, want: "--k3s-token-file"},
		"a playbook from before": {want: "k3s-rotate-token", edit: func(t *testing.T, b *k3sBench) {
			b.write(t, filepath.Join(b.settings.Product, "ansible", "install.yml"), "- hosts: k3s\n")
		}},
		"no checkout":         {want: "--product", edit: func(_ *testing.T, b *k3sBench) { b.settings.Product = b.file("nowhere"); b.ready() }},
		"no ansible-playbook": {want: "ansible-playbook is not installed", edit: func(_ *testing.T, b *k3sBench) { b.ansible.Missing = []string{"ansible-playbook"} }},
		"tags in the environment": {want: "ANSIBLE_RUN_TAGS", edit: func(_ *testing.T, b *k3sBench) {
			b.getenv["ANSIBLE_RUN_TAGS"] = "k3s-destroy"
		}},
		"tags left out in the environment": {want: "ANSIBLE_SKIP_TAGS", edit: func(_ *testing.T, b *k3sBench) {
			b.getenv["ANSIBLE_SKIP_TAGS"] = "never"
		}},
	} {
		t.Run(name, func(t *testing.T) {
			b := newK3sBench(t)
			if tt.edit != nil {
				tt.edit(t, b)
			}
			tt.o.items, tt.o.bundle = []string{"vault-root", "k3s-token"}, b.file("new.yaml")
			err := b.run(t, tt.o)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %v, want one saying %q", err, tt.want)
			}
			b.untouched(t)
			if len(b.ansible.Calls) != 0 {
				t.Error("the playbook ran")
			}
		})
	}
}

// The other items need no workspace, only the token for the bundle.
func TestTheInventorysTokenIsTheDefault(t *testing.T) {
	b := newK3sBench(t)
	b.write(t, filepath.Join(b.settings.Product, "ansible", "install.yml"), "- hosts: k3s\n")
	if err := b.run(t, options{items: []string{"vault-root"}, bundle: b.file("new.yaml")}); err != nil {
		t.Fatal(err)
	}
	if got := b.bundle(t, "new.yaml").K3s; got == nil || got.Token != k3sToken("one") || len(got.PreviousTokens) != 0 {
		t.Error("the bundle must hold the inventory's token, and no other")
	}

	b = newK3sBench(t)
	if err := b.run(t, options{items: []string{"vault-root"}, noK3s: true, bundle: b.file("new.yaml")}); err != nil {
		t.Fatal(err)
	}
	if b.bundle(t, "new.yaml").K3s != nil {
		t.Error("--no-k3s and the bundle holds a token")
	}
}

// The inventory's token may be older than a rotation done elsewhere. While one
// is under way the servers do not agree, so nobody asks them.
func TestAStaleTokenIsRefusedUnlessItIsBeingReplaced(t *testing.T) {
	replaced := func(context.Context, string) error { return errors.New("it was replaced since") }
	b := newK3sBench(t)
	err := b.run(t, options{items: []string{"vault-root"}, bundle: b.file("new.yaml"), inUse: replaced})
	if err == nil || !strings.Contains(err.Error(), "it was replaced since") {
		t.Errorf("error %v, want the servers'", err)
	}
	b.untouched(t)

	b = newK3sBench(t)
	b.ansible.Handle = func(runner.Cmd) error { return errors.New("a1 did not come back") }
	if err := b.run(t, options{items: []string{"k3s-token"}, bundle: b.file("new.yaml"), inUse: replaced}); err == nil || strings.Contains(err.Error(), "replaced since") {
		t.Errorf("error %v, want the play's alone", err)
	}
	b.ready()
	if err := b.run(t, options{items: []string{"vault-root"}, bundle: b.file("other.yaml"), inUse: replaced}); err == nil || strings.Contains(err.Error(), "replaced since") {
		t.Errorf("error %v, want one about the token that is left", err)
	}
	if !b.ValidToken(b.bundle(t, "other.yaml").Vault.RootToken) {
		t.Error("the bundle does not hold the new root token")
	}

	// What is left changes nothing, and that bundle holds the rest.
	b.ready()
	if err := b.run(t, options{resume: true, bundle: b.file("third.yaml")}); err == nil {
		t.Error("no error")
	}
	if _, err := os.Stat(b.file("third.yaml")); err == nil {
		t.Error("a bundle was written, and nothing in it is new")
	}
}

func TestTheServersAreAskedOnce(t *testing.T) {
	b, asked := newK3sBench(t), 0
	inUse := func(context.Context, string) error { asked++; return nil }
	if err := b.run(t, options{items: []string{"vault-root"}, bundle: b.file("new.yaml"), inUse: inUse}); err != nil {
		t.Fatal(err)
	}
	if asked != 1 {
		t.Errorf("asked %d times: a warning would show as often", asked)
	}
}

// A stopped run changed secrets and could not write the bundle. What is left
// then changes none of them, and the owner still has nothing that opens the
// cluster.
func TestABundleThatIsOwedIsWritten(t *testing.T) {
	down := errors.New("a1 did not come back")
	for name, second := range map[string]error{"the second run finishes": nil, "the second run stops too": down} {
		t.Run(name, func(t *testing.T) {
			b := newK3sBench(t)
			folder := b.file("folder")
			if err := os.Mkdir(folder, 0o700); err != nil {
				t.Fatal(err)
			}
			b.ansible.Handle = func(runner.Cmd) error {
				// A run killed here must leave it said.
				if j, err := rotate.LoadJournal(b.file("journal.json")); err != nil || !j.Owed {
					t.Errorf("the journal owes no bundle while secrets change (%v)", err)
				}
				return errors.Join(os.WriteFile(b.tokenFile, []byte(k3sToken("two")), 0o600), os.RemoveAll(folder), down)
			}
			if err := b.run(t, options{items: []string{"vault-root", "k3s-token"}, bundle: filepath.Join(folder, "a.yaml")}); err == nil {
				t.Fatal("no error")
			}
			b.ready()
			b.ansible.Handle = func(runner.Cmd) error { return second }
			if err := b.run(t, options{resume: true, bundle: b.file("b.yaml")}); (err == nil) != (second == nil) {
				t.Errorf("error %v", err)
			}
			got := b.bundle(t, "b.yaml")
			if !b.ValidToken(got.Vault.RootToken) || got.K3s.Token != k3sToken("two") {
				t.Error("the bundle does not hold the secrets in use")
			}
		})
	}
}

// Only removing the journal failed: who asks for a bundle gets one.
func TestResumingARunThatIsOverWritesABundle(t *testing.T) {
	b := newK3sBench(t)
	b.write(t, b.file("journal.json"), `{"requested": ["vault-root"], "done": ["vault-root"]}`)
	if err := b.run(t, options{resume: true, bundle: b.file("new.yaml")}); err != nil {
		t.Fatal(err)
	}
	if b.bundle(t, "new.yaml").Vault.RootToken != b.RootToken {
		t.Error("the bundle does not hold the token in use")
	}
}

// Another computer began the rotation, so what its bundle holds is unknown
// here.
func TestFinishingTheRunOfAnotherComputerWritesABundle(t *testing.T) {
	b := newK3sBench(t)
	b.ansible.Handle = nil // the token is already the new one
	if err := b.run(t, options{items: []string{"k3s-token"}, bundle: b.file("new.yaml")}); err != nil {
		t.Fatal(err)
	}
	if got := b.bundle(t, "new.yaml").K3s; got.Token != k3sToken("one") || len(got.PreviousTokens) != 0 {
		t.Error("the bundle must hold the token in use, and call no token replaced")
	}
}

// Everything is replaced, and the owner has nothing that opens it: the run is
// not over, and resuming it writes the bundle.
func TestTheJournalStaysUntilTheBundleIsWritten(t *testing.T) {
	b := newBench(t)
	gone := b.file("folder")
	if err := os.Mkdir(gone, 0o700); err != nil {
		t.Fatal(err)
	}
	b.OnAnswer = func(_, path string) {
		if path == "auth/token/revoke-self" {
			_ = os.Remove(gone)
		}
	}
	err := b.run(t, options{items: []string{"vault-root"}, noK3s: true, bundle: filepath.Join(gone, "new.yaml")})
	if err == nil || !strings.Contains(err.Error(), "ohmlab rotate --resume") {
		t.Fatalf("error %v, want one saying how to write the bundle", err)
	}

	b.OnAnswer = nil
	b.answer(ui.Human, "rotate\n")
	b.Fail("sys/generate-root/attempt", http.StatusInternalServerError) // nothing is replaced again
	if err := b.run(t, options{resume: true, noK3s: true, bundle: b.file("new.yaml")}); err != nil {
		t.Fatal(err)
	}
	if !b.ValidToken(b.bundle(t, "new.yaml").Vault.RootToken) {
		t.Error("the bundle does not hold the token that works now")
	}
	if _, err := os.Stat(b.file("journal.json")); err == nil {
		t.Error("the journal of a run that is over is still there")
	}
}
