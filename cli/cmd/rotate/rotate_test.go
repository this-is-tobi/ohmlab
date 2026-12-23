package rotate

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	corev1client "k8s.io/client-go/kubernetes/typed/core/v1"
	"k8s.io/client-go/rest"
	k8stesting "k8s.io/client-go/testing"
	"sigs.k8s.io/yaml"

	"github.com/this-is-tobi/ohmlab/cli/internal/agents/agentstest"
	"github.com/this-is-tobi/ohmlab/cli/internal/breakglass"
	"github.com/this-is-tobi/ohmlab/cli/internal/rotate"
	"github.com/this-is-tobi/ohmlab/cli/internal/ui"
	"github.com/this-is-tobi/ohmlab/cli/internal/vault"
	"github.com/this-is-tobi/ohmlab/cli/internal/vault/vaulttest"
)

// bench is a cluster with a Vault and no cloud replica, and an operator who
// types answers.
type bench struct {
	*vaulttest.Server
	env  rotate.Env
	kube *fake.Clientset
	out  bytes.Buffer
	dir  string
}

func newBench(t *testing.T) *bench {
	t.Helper()
	b := &bench{Server: vaulttest.New(t, vaulttest.Options{}), dir: t.TempDir()}
	data := map[string][]byte{"vault-root": []byte(b.RootToken)}
	for i, k := range b.UnsealKeys {
		data["vault-unseal-"+strconv.Itoa(i)] = []byte(k)
	}
	b.kube = fake.NewClientset(&corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Namespace: breakglass.VaultNamespace, Name: breakglass.VaultSecret}, Data: data})
	b.env = rotate.Env{Kube: b.kube, Dynamic: agentstest.Hub(t, b.kube, nil), Now: time.Now, Vault: func(_ context.Context, token string) (*vault.Client, func(), error) {
		c, err := vault.NewClient(vault.ClientConfig{Address: b.URL})
		if err != nil {
			return nil, nil, err
		}
		c.UseToken(token)
		return c, func() {}, nil
	}}
	b.answer(ui.Human, "rotate\n")
	return b
}

func (b *bench) answer(mode ui.Mode, typed string) {
	b.env.UI = ui.New(ui.Options{Out: &b.out, Err: &b.out, In: strings.NewReader(typed), Mode: mode})
}

func (b *bench) file(name string) string { return filepath.Join(b.dir, name) }

func (b *bench) options(o options) options {
	o.journal = b.file("journal.json")
	return o
}

func (b *bench) run(t *testing.T, o options) error {
	t.Helper()
	return run(t.Context(), b.env, "lab", b.options(o))
}

// untouched fails when Vault or the cluster got anything but reads.
func (b *bench) untouched(t *testing.T) {
	t.Helper()
	for _, call := range b.Calls() {
		if !strings.HasPrefix(call, "GET ") {
			t.Errorf("Vault got %s", call)
		}
	}
	for _, a := range b.kube.Actions() {
		if verb := a.GetVerb(); verb != "get" && verb != "list" {
			t.Errorf("the cluster got %s %s", verb, a.GetResource().Resource)
		}
	}
	if _, err := os.Stat(b.file("journal.json")); err == nil {
		t.Error("a journal was written")
	}
}

func (b *bench) bundle(t *testing.T, name string) breakglass.Bundle {
	t.Helper()
	raw, err := os.ReadFile(b.file(name))
	if err != nil {
		t.Fatal(err)
	}
	var out breakglass.Bundle
	if err := yaml.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestEverythingIsCheckedBeforeAnythingRotates(t *testing.T) {
	both := []string{"vault-root", "unseal-keys"}
	for name, tt := range map[string]struct {
		o    func(b *bench) options
		edit func(b *bench)
		want string
	}{
		"no bundle file": {o: func(*bench) options { return options{items: both, noK3s: true} }, want: "--bundle"},
		"a bundle file that exists": {
			o:    func(b *bench) options { return options{items: both, noK3s: true, bundle: b.file("old.yaml")} },
			edit: func(b *bench) { _ = os.WriteFile(b.file("old.yaml"), []byte("x"), 0o600) },
			want: "old.yaml",
		},
		"a bundle in a folder that does not exist": {
			o:    func(b *bench) options { return options{items: both, noK3s: true, bundle: b.file("no/new.yaml")} },
			want: "new.yaml",
		},
		"no k3s token": {o: func(b *bench) options { return options{items: both, bundle: b.file("new.yaml")} }, want: "--k3s-token-file"},
		"no terminal": {
			o:    func(b *bench) options { return options{items: both, noK3s: true, bundle: b.file("new.yaml")} },
			edit: func(b *bench) { b.answer(ui.JSON, "") },
			want: "--yes",
		},
		"another word than rotate": {
			o:    func(b *bench) options { return options{items: both, noK3s: true, bundle: b.file("new.yaml")} },
			edit: func(b *bench) { b.answer(ui.Human, "yes\n") },
			want: "nothing was changed",
		},
		"a Vault nobody unseals from the cluster": {
			o: func(b *bench) options { return options{items: both, noK3s: true, bundle: b.file("new.yaml")} },
			edit: func(b *bench) {
				b.kube = fake.NewClientset()
				b.env.Kube = b.kube
			},
			want: "vault-unseal-keys",
		},
		"an unknown item": {o: func(b *bench) options {
			return options{items: []string{"door"}, noK3s: true, bundle: b.file("new.yaml")}
		}, want: "door"},
		"items and --exposed": {
			o: func(b *bench) options {
				return options{items: both, exposed: "bundle", noK3s: true, bundle: b.file("new.yaml")}
			},
			want: "--exposed",
		},
		"nothing to resume": {o: func(b *bench) options { return options{resume: true, noK3s: true, bundle: b.file("new.yaml")} }, want: "this computer"},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t)
			if tt.edit != nil {
				tt.edit(b)
			}
			err := b.run(t, tt.o(b))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %v, want one saying %q", err, tt.want)
			}
			b.untouched(t)
			if _, err := os.Stat(b.file("new.yaml")); err == nil {
				t.Error("a bundle was written")
			}
		})
	}
}

func TestDryRunChangesNothing(t *testing.T) {
	b := newBench(t)
	if err := b.run(t, options{items: []string{"unseal-keys", "vault-root"}, dryRun: true}); err != nil {
		t.Fatal(err)
	}
	b.untouched(t)
	root, unseal := strings.Index(b.out.String(), "vault-root:"), strings.Index(b.out.String(), "unseal-keys:")
	if root < 0 || unseal < root {
		t.Errorf("the plan must list vault-root, then unseal-keys:\n%s", b.out.String())
	}
}

func TestWithNoArgumentItListsWhatItCanRotate(t *testing.T) {
	b := newBench(t)
	if err := b.run(t, options{}); err != nil {
		t.Fatal(err)
	}
	b.untouched(t)
	for _, want := range []string{"cloud-key", "vault-root", "unseal-keys", "k3s-token", "replica-passwords", "--exposed", "kubeconfig"} {
		if !strings.Contains(b.out.String(), want) {
			t.Errorf("the list lacks %s:\n%s", want, b.out.String())
		}
	}
}

func TestRotatingWritesANewBundle(t *testing.T) {
	b := newBench(t)
	if err := b.run(t, options{items: []string{"vault-root", "unseal-keys"}, noK3s: true, bundle: b.file("new.yaml")}); err != nil {
		t.Fatal(err)
	}
	got := b.bundle(t, "new.yaml")
	if !b.ValidToken(got.Vault.RootToken) || b.ValidToken(b.RootToken) {
		t.Error("the bundle must hold the token that works now")
	}
	live := b.LiveShares()
	if len(got.Vault.UnsealKeys) != len(live) || !slices.Contains(live, got.Vault.UnsealKeys[0]) {
		t.Error("the bundle must hold the unseal keys in use")
	}
	if len(got.Vault.PreviousUnsealKeys) != 1 || !slices.Equal(got.Vault.PreviousUnsealKeys[0].UnsealKeys, b.UnsealKeys) {
		t.Error("the bundle must hold the keys older snapshots need")
	}
	if info, err := os.Stat(b.file("new.yaml")); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("%v, %v: want mode 0600", info.Mode(), err)
	}
	if strings.Contains(b.out.String(), got.Vault.RootToken) || strings.Contains(b.out.String(), live[0]) {
		t.Error("a value is printed")
	}
}

func TestTheBundleIsWrittenEvenWhenALaterItemFails(t *testing.T) {
	b := newBench(t)
	// The rekey starts, and its first key is not taken.
	b.Fail("sys/rekey/update", http.StatusServiceUnavailable)
	err := b.run(t, options{items: []string{"vault-root", "unseal-keys"}, noK3s: true, bundle: b.file("new.yaml")})
	if err == nil || !strings.Contains(err.Error(), "ohmlab rotate --resume") {
		t.Fatalf("error %v, want one naming ohmlab rotate --resume", err)
	}
	if got := b.bundle(t, "new.yaml"); !b.ValidToken(got.Vault.RootToken) {
		t.Error("the bundle does not hold the new root token")
	}

	b.Fail("sys/rekey/update", 0)
	b.answer(ui.Human, "rotate\n")
	token := b.bundle(t, "new.yaml").Vault.RootToken
	if err := b.run(t, options{resume: true, noK3s: true, bundle: b.file("newer.yaml")}); err != nil {
		t.Fatal(err)
	}
	got := b.bundle(t, "newer.yaml")
	if got.Vault.RootToken != token {
		t.Error("--resume rotated the root token again")
	}
	if len(got.Vault.PreviousUnsealKeys) != 1 {
		t.Error("--resume did not rotate the unseal keys")
	}
}

// A run that changed nothing must not leave another copy of every secret.
func TestNoBundleWhenNothingChanged(t *testing.T) {
	b := newBench(t)
	b.Fail("sys/generate-root/attempt", http.StatusInternalServerError)
	if err := b.run(t, options{items: []string{"vault-root"}, noK3s: true, bundle: b.file("new.yaml")}); err == nil {
		t.Fatal("no error")
	}
	if _, err := os.Stat(b.file("new.yaml")); err == nil {
		t.Error("a bundle was written")
	}
}

// Another computer may have started the run, so its journal is not here.
func TestResumeFinishesStagedKeysWithoutAJournal(t *testing.T) {
	b := newBench(t)
	b.Fail("sys/rekey/verify", http.StatusServiceUnavailable)
	err := b.run(t, options{items: []string{"unseal-keys"}, noK3s: true, bundle: b.file("new.yaml")})
	if err == nil {
		t.Fatal("no error")
	}
	if _, err := os.Stat(b.file("new.yaml")); err == nil {
		t.Error("a bundle was made while nobody knows which keys Vault takes")
	}
	b.Fail("sys/rekey/verify", 0)
	if err := os.Remove(b.file("journal.json")); err != nil {
		t.Fatal(err)
	}
	b.answer(ui.Human, "rotate\n")
	if err := b.run(t, options{resume: true, noK3s: true, bundle: b.file("new.yaml")}); err != nil {
		t.Fatal(err)
	}
	if got := b.bundle(t, "new.yaml"); !slices.Contains(b.LiveShares(), got.Vault.UnsealKeys[0]) {
		t.Error("the bundle does not hold the keys Vault takes")
	}
}

func TestExposedEndsWithAnErrorWhileSomethingIsLeft(t *testing.T) {
	b := newBench(t)
	err := b.run(t, options{exposed: "bundle", noK3s: true, bundle: b.file("new.yaml")})
	if err == nil || !strings.Contains(err.Error(), "still exposed") {
		t.Errorf("error %v, want one saying something is still exposed", err)
	}
	if want := "every Kubernetes Secret and the cluster CA"; !strings.Contains(b.out.String(), want) {
		t.Errorf("%s is not listed as left:\n%s", want, b.out.String())
	}
	if b.ValidToken(b.RootToken) || len(b.bundle(t, "new.yaml").Vault.PreviousUnsealKeys) != 1 {
		t.Error("what could be rotated was not")
	}

	b = newBench(t)
	if err := b.run(t, options{exposed: "unseal-keys", noK3s: true, bundle: b.file("new.yaml")}); err != nil {
		t.Errorf("nothing is left after unseal-keys, got %v", err)
	}

	// Nothing of these can be rotated here yet: no bundle to ask for.
	b = newBench(t)
	if err := b.run(t, options{exposed: "kubeconfig"}); err == nil || strings.Contains(err.Error(), "--bundle") {
		t.Errorf("error %v, want what is left", err)
	}
	b.untouched(t)
}

// What a stopped run was about is still said at the end of the one that
// finishes it.
func TestResumeStillSaysWhatIsLeft(t *testing.T) {
	b := newBench(t)
	b.Fail("sys/rekey/update", http.StatusInternalServerError)
	if err := b.run(t, options{exposed: "bundle", noK3s: true, bundle: b.file("new.yaml")}); err == nil {
		t.Fatal("no error")
	}
	b.Fail("sys/rekey/update", 0)
	b.answer(ui.Human, "rotate\n")
	b.out.Reset()
	err := b.run(t, options{resume: true, noK3s: true, bundle: b.file("newer.yaml")})
	if err == nil || !strings.Contains(err.Error(), "still exposed") || !strings.Contains(b.out.String(), "the cluster CA") {
		t.Errorf("error %v, output:\n%s", err, b.out.String())
	}
}

// Between Vault switching and the Secret saying so, nothing else can run: the
// other items need keys that work.
func TestHalfDoneUnsealKeysComeFirstWhateverIsAsked(t *testing.T) {
	for name, o := range map[string]options{
		"the same command": {items: []string{"vault-root", "unseal-keys"}},
		"another item":     {items: []string{"vault-root"}},
		"resume":           {resume: true},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t)
			b.loseSecondWrite()
			if err := b.run(t, options{items: []string{"vault-root", "unseal-keys"}, noK3s: true, bundle: b.file("a.yaml")}); err == nil {
				t.Fatal("no error")
			}
			b.answer(ui.Human, "rotate\n")
			o.noK3s, o.bundle = true, b.file("b.yaml")
			if err := b.run(t, o); err != nil {
				t.Fatal(err)
			}
			got := b.bundle(t, "b.yaml")
			if !slices.Contains(b.LiveShares(), got.Vault.UnsealKeys[0]) || !b.ValidToken(got.Vault.RootToken) || b.ValidToken(b.RootToken) {
				t.Error("the bundle must open Vault, and the leaked token must not")
			}
		})
	}
}

// loseSecondWrite has the unseal keys' promotion fail once: the root token is
// written first, then the staged keys, then them.
func (b *bench) loseSecondWrite() {
	n := 0
	b.kube.PrependReactor("update", "secrets", func(k8stesting.Action) (bool, runtime.Object, error) {
		if n++; n == 3 {
			return true, nil, errors.New("connection reset")
		}
		return false, nil, nil
	})
}

func TestWhatIsLeftIsSaidEvenWhenAnotherRunIsUnfinished(t *testing.T) {
	b := newBench(t)
	b.Fail("sys/rekey/update", http.StatusInternalServerError)
	if err := b.run(t, options{items: []string{"unseal-keys"}, noK3s: true, bundle: b.file("a.yaml")}); err == nil {
		t.Fatal("no error")
	}
	b.answer(ui.Human, "rotate\n")
	b.out.Reset()
	err := b.run(t, options{exposed: "vault-root", noK3s: true, bundle: b.file("b.yaml")})
	if err == nil {
		t.Fatal("exit 0, though every value in Vault is still exposed")
	}
	for _, want := range []string{"every value stored in Vault", "unseal-keys", "--resume"} {
		if !strings.Contains(b.out.String()+err.Error(), want) {
			t.Errorf("nothing says %q:\n%s\n%v", want, b.out.String(), err)
		}
	}
}

// strict is a cluster that, unlike the fake, heeds the caller's context when a
// Secret is read.
type strict struct {
	kubernetes.Interface
	corev1client.CoreV1Interface
	corev1client.SecretInterface
}

func (s strict) CoreV1() corev1client.CoreV1Interface { return s }

func (s strict) Secrets(namespace string) corev1client.SecretInterface {
	s.SecretInterface = s.CoreV1Interface.Secrets(namespace)
	return s
}

func (s strict) Get(ctx context.Context, name string, o metav1.GetOptions) (*corev1.Secret, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return s.SecretInterface.Get(ctx, name, o)
}

// RESTClient is in two of the interfaces above.
func (s strict) RESTClient() rest.Interface { return nil }

// Stopping the command must not cost the owner the bundle of what changed.
func TestTheBundleIsWrittenWhenTheRunIsStopped(t *testing.T) {
	b := newBench(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	b.OnAnswer = func(_, path string) {
		if path == "auth/token/revoke-self" {
			cancel()
		}
	}
	b.env.Kube = strict{Interface: b.kube, CoreV1Interface: b.kube.CoreV1()}
	err := run(ctx, b.env, "lab", b.options(options{items: []string{"vault-root", "unseal-keys"}, noK3s: true, bundle: b.file("new.yaml")}))
	if !errors.Is(err, context.Canceled) {
		t.Errorf("error %v, want one saying it was stopped", err)
	}
	if !b.ValidToken(b.bundle(t, "new.yaml").Vault.RootToken) || b.ValidToken(b.RootToken) {
		t.Error("the bundle must hold the new root token, and the old one be revoked")
	}
}

// A cloud key needs its provider, the token every node: neither holds back the
// items that need the cluster alone.
func TestAStuckItemDoesNotHoldBackTheRest(t *testing.T) {
	for _, tt := range []struct {
		left []string
		want string
	}{
		{[]string{"cloud-key", "vault-root", "unseal-keys"}, "ohmlab rotate vault-root unseal-keys"},
		{[]string{"replica-passwords", "k3s-token"}, "ohmlab rotate replica-passwords"},
		{left: []string{"cloud-key"}},
		{left: []string{"unseal-keys", "k3s-token"}},
		{},
	} {
		if got := theRest(tt.left); !strings.Contains(got, tt.want) || (tt.want == "") != (got == "") {
			t.Errorf("%v left: %q, want it to say %q", tt.left, got, tt.want)
		}
	}
}
