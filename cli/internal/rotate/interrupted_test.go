package rotate

// What a run leaves when it is stopped, loses an answer, or meets another
// writer, and what the next one makes of it.

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes"
	corev1client "k8s.io/client-go/kubernetes/typed/core/v1"
	"k8s.io/client-go/rest"
	k8stesting "k8s.io/client-go/testing"

	"github.com/this-is-tobi/ohmlab/cli/internal/ui"
)

// stopAt runs item and stops it, as Ctrl-C does, when Vault has done what path
// asks for the nth time and before its answer is read.
func (c *cluster) stopAt(t *testing.T, item Item, path string, nth int) error {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	n := 0
	c.OnAnswer = func(method, p string) {
		if method != "GET" && p == path {
			if n++; n == nth {
				cancel()
			}
		}
	}
	defer func() { c.OnAnswer = nil }()
	err := item.Run(ctx, c.env)
	if n < nth {
		t.Fatalf("%s was called %d times, the test wants %d", path, n, nth)
	}
	return err
}

func (c *cluster) answer(typed string, yes bool) {
	c.env.UI = ui.New(ui.Options{Out: c.out, Err: c.out, In: strings.NewReader(typed), Mode: ui.Human, Yes: yes})
}

func TestAStopNeverSeparatesVaultFromItsSecret(t *testing.T) {
	for _, at := range []struct {
		path string
		nth  int
	}{
		{"sys/rekey/init", 1}, {"sys/rekey/update", 1}, {"sys/rekey/update", 3},
		{"sys/rekey/verify", 1}, {"sys/rekey/verify", 3},
		{"sys/generate-root/attempt", 1}, {"sys/generate-root/update", 2},
		{"auth/token/revoke-accessor", 1}, {"sys/rotate", 1},
	} {
		t.Run(at.path+" "+strconv.Itoa(at.nth), func(t *testing.T) {
			c := newCluster(t)
			_ = c.stopAt(t, UnsealKeys(), at.path, at.nth)
			if !sameKeys(c.stored(t, ""), c.LiveShares()) {
				t.Error("the Secret does not list the keys Vault takes")
			}
			if c.staged(t) != 0 || c.RekeyRunning() || c.GenerateRunning() {
				t.Errorf("left behind: %d staged keys, rekey %v, root generation %v", c.staged(t), c.RekeyRunning(), c.GenerateRunning())
			}
			if err := UnsealKeys().Run(t.Context(), c.env); err != nil {
				t.Errorf("the next run: %v", err)
			}
		})
	}
}

func TestAStopNeverLeavesADeadRootTokenStored(t *testing.T) {
	for _, at := range []struct {
		path string
		nth  int
	}{
		{"sys/generate-root/attempt", 1}, {"sys/generate-root/update", 1}, {"sys/generate-root/update", 3}, {"auth/token/revoke-self", 1},
	} {
		t.Run(at.path+" "+strconv.Itoa(at.nth), func(t *testing.T) {
			c := newCluster(t)
			_ = c.stopAt(t, VaultRoot(), at.path, at.nth)
			if !c.ValidToken(c.secret(t)["vault-root"]) {
				t.Fatal("the stored root token does not work")
			}
			if c.GenerateRunning() {
				t.Error("an attempt is left running")
			}
			if err := VaultRoot().Run(t.Context(), c.env); err != nil {
				t.Errorf("the next run: %v", err)
			}
			if c.ValidToken(c.RootToken) {
				t.Error("the leaked token still works after a run that succeeded")
			}
		})
	}
}

// stoppedWriting is a cluster whose operator presses Ctrl-C as a Secret is
// being written. Unlike the fake, it heeds the caller's context.
type stoppedWriting struct {
	kubernetes.Interface
	corev1client.CoreV1Interface
	corev1client.SecretInterface
	stop func()
}

func (s stoppedWriting) CoreV1() corev1client.CoreV1Interface { return s }

func (s stoppedWriting) Secrets(namespace string) corev1client.SecretInterface {
	s.SecretInterface = s.CoreV1Interface.Secrets(namespace)
	return s
}

func (s stoppedWriting) Update(ctx context.Context, secret *corev1.Secret, o metav1.UpdateOptions) (*corev1.Secret, error) {
	s.stop()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return s.SecretInterface.Update(ctx, secret, o)
}

// RESTClient is in two of the interfaces above.
func (s stoppedWriting) RESTClient() rest.Interface { return nil }

// The new token is stored: stopping there must not leave the leaked one.
func TestAStopDuringTheWriteStillRevokesTheLeakedToken(t *testing.T) {
	c := newCluster(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	c.env.Kube = stoppedWriting{Interface: c.kube, CoreV1Interface: c.kube.CoreV1(), stop: cancel}
	if err := VaultRoot().Run(ctx, c.env); err != nil {
		t.Error(err)
	}
	if c.ValidToken(c.RootToken) || !c.ValidToken(c.secret(t)["vault-root"]) {
		t.Error("the stored token must work, and the leaked one must not")
	}
}

// An API server refuses a write made from an older read; the code must give
// it the chance to.
func TestAChangeMadeMeanwhileIsNotOverwritten(t *testing.T) {
	for name, tt := range map[string]struct {
		item Item
		path string
	}{
		"vault-root":  {VaultRoot(), "sys/generate-root/attempt"},
		"unseal-keys": {UnsealKeys(), "sys/rekey/init"},
	} {
		t.Run(name, func(t *testing.T) {
			c := newCluster(t)
			wrote := false
			c.OnCall = func(method, path string) {
				if path == tt.path && method == "PUT" && !wrote {
					wrote = true
					c.someoneWrites(t, "vault-test", "theirs")
				}
			}
			if err := tt.item.Run(t.Context(), c.env); err == nil {
				t.Error("no error")
			}
			if c.secret(t)["vault-test"] != "theirs" {
				t.Error("the other writer's change is lost")
			}
			if !c.ValidToken(c.RootToken) || c.rootTokens(t) != 1 || c.RekeyRunning() || !sameKeys(c.stored(t, ""), c.LiveShares()) {
				t.Error("something of the failed run is left")
			}
		})
	}
}

// Another writer comes right after the write: the new token is stored all the
// same, and must not be revoked.
func TestAChangeRightAfterTheWriteIsNotAFailure(t *testing.T) {
	c := newCluster(t)
	first := true
	c.kube.PrependReactor("get", "secrets", func(k8stesting.Action) (bool, runtime.Object, error) {
		if !first {
			return false, nil, nil
		}
		o, err := c.kube.Tracker().Get(corev1.SchemeGroupVersion.WithResource("secrets"), vaultNamespace, unsealName)
		if err != nil {
			return true, nil, err
		}
		s := o.(*corev1.Secret).DeepCopy()
		if string(s.Data["vault-root"]) == c.RootToken {
			return false, nil, nil
		}
		first = false
		s.Data["vault-test"] = []byte("theirs")
		return true, s, c.kube.Tracker().Update(corev1.SchemeGroupVersion.WithResource("secrets"), s, vaultNamespace)
	})
	if err := VaultRoot().Run(t.Context(), c.env); err != nil {
		t.Fatal(err)
	}
	if !c.ValidToken(c.secret(t)["vault-root"]) || c.ValidToken(c.RootToken) {
		t.Error("the stored token must work, and the old one must not")
	}
}

// A writer that puts back an older copy: the write succeeded, and is gone.
func TestAWriteThatIsUndoneIsNotASuccess(t *testing.T) {
	c := newCluster(t)
	secrets := corev1.SchemeGroupVersion.WithResource("secrets")
	before, err := c.kube.Tracker().Get(secrets, vaultNamespace, unsealName)
	if err != nil {
		t.Fatal(err)
	}
	c.kube.PrependReactor("update", "secrets", func(a k8stesting.Action) (bool, runtime.Object, error) {
		return true, before.DeepCopyObject(), nil
	})
	if err := VaultRoot().Run(t.Context(), c.env); !errors.Is(err, errUnknown) {
		t.Errorf("error %v, want errUnknown", err)
	}
	if !c.ValidToken(c.RootToken) {
		t.Error("the token the Secret still holds was revoked")
	}
}

// A write whose answer is lost may still land after it is read back: until
// the API server says no, the new token has to stay.
func TestAnUnclearWriteRevokesNothing(t *testing.T) {
	c := newCluster(t)
	c.failUpdate(1, false, errors.New("connection reset"))
	err := VaultRoot().Run(t.Context(), c.env)
	if !errors.Is(err, errUnknown) {
		t.Fatalf("error %v, want errUnknown", err)
	}
	if !c.ValidToken(c.RootToken) || c.rootTokens(t) != 2 {
		t.Error("both root tokens must still work")
	}
	if err := VaultRoot().Run(t.Context(), c.env); err != nil {
		t.Errorf("the next run: %v", err)
	}
}

func TestAForbiddenWriteUndoesTheNewToken(t *testing.T) {
	c := newCluster(t)
	c.failUpdate(1, false, apierrors.NewForbidden(corev1.Resource("secrets"), unsealName, errors.New("no")))
	if err := VaultRoot().Run(t.Context(), c.env); err == nil || errors.Is(err, errUnknown) {
		t.Errorf("error %v, want a plain refusal", err)
	}
	if n := c.rootTokens(t); n != 1 || !c.ValidToken(c.RootToken) {
		t.Errorf("%d root tokens, want the old one alone", n)
	}
}

// Vault keeps an attempt whose run was killed, and refuses another.
func TestAnAbandonedAttemptIsCancelledAfterAYes(t *testing.T) {
	begin := func(t *testing.T, c *cluster) {
		t.Helper()
		client, stop, err := c.env.Vault(t.Context(), c.RootToken)
		if err != nil {
			t.Fatal(err)
		}
		defer stop()
		if _, err := client.StartRekey(t.Context(), c.UnsealKeys, 5, 3); err != nil {
			t.Fatal(err)
		}
		c.BeginGenerateRoot()
	}
	for _, item := range []Item{VaultRoot(), UnsealKeys()} {
		c := newCluster(t)
		begin(t, c)
		c.answer("n\n", false)
		if err := item.Run(t.Context(), c.env); err == nil {
			t.Errorf("%s: no error though an attempt runs", item.Name)
		}
		if !c.RekeyRunning() || !c.GenerateRunning() {
			t.Errorf("%s: an attempt was cancelled without a yes", item.Name)
		}
		c.answer("y\ny\n", false)
		if err := item.Run(t.Context(), c.env); err != nil {
			t.Errorf("%s after a yes: %v", item.Name, err)
		}
		if c.GenerateRunning() {
			t.Errorf("%s: the attempt is still there", item.Name)
		}
	}
}

// A sealed Vault with keys staged looks lost, and is not.
func TestStagedKeysAreNamedWhenVaultCannotBeAsked(t *testing.T) {
	c := newCluster(t)
	c.failUpdate(2, false, conflict)
	if err := UnsealKeys().Run(t.Context(), c.env); err == nil {
		t.Fatal("no error")
	}
	c.Fail("auth/token/lookup-self", 503)
	for name, call := range map[string]func() error{
		"run":      func() error { return UnsealKeys().Run(t.Context(), c.env) },
		"describe": func() error { _, err := UnsealKeys().Describe(t.Context(), c.env); return err },
	} {
		err := call()
		if err == nil || !strings.Contains(err.Error(), "next-vault-unseal-") || !strings.Contains(err.Error(), "vault operator unseal") {
			t.Errorf("%s: error %v, want one saying which keys may open Vault", name, err)
		}
	}
	c = newCluster(t)
	c.Fail("auth/token/lookup-self", 503)
	if err := UnsealKeys().Run(t.Context(), c.env); err == nil || strings.Contains(err.Error(), "next-vault-unseal-") {
		t.Errorf("error %v: nothing is staged here", err)
	}
}

// The last check is what tells the owner their record is right.
func TestStoredKeysVaultDoesNotTakeAreAnError(t *testing.T) {
	c := newCluster(t)
	verified := 0
	c.OnAnswer = func(_, path string) {
		if path == "sys/rekey/verify" {
			if verified++; verified == 3 {
				c.SetLiveShares([]string{"b0", "b1", "b2", "b3", "b4"})
			}
		}
	}
	if err := UnsealKeys().Run(t.Context(), c.env); err == nil || !strings.Contains(err.Error(), "do not restart") {
		t.Errorf("error %v, want one saying not to restart Vault", err)
	}
}

func TestUnsealKeysSaysWhatTheLeakedOnesStillOpen(t *testing.T) {
	c := newCluster(t)
	if err := UnsealKeys().Run(t.Context(), c.env); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(c.out.String(), "snapshots taken before") {
		t.Errorf("nothing about older snapshots:\n%s", c.out)
	}
}

func TestAStoppedRunDoesNotBeginAnotherItem(t *testing.T) {
	var r recorder
	env, _ := screen()
	ctx, cancel := context.WithCancel(t.Context())
	first := r.item("a", nil)
	run := first.Run
	first.Run = func(ctx context.Context, env Env) error { cancel(); return run(ctx, env) }
	j := &Journal{Requested: []string{"a", "b"}}
	err := Run(ctx, env, []Item{first, r.item("b", nil)}, j, t.TempDir()+"/rotate.json")
	if !errors.Is(err, context.Canceled) || !slices.Equal(r.ran, []string{"a"}) || !slices.Equal(j.Done, []string{"a"}) {
		t.Errorf("error %v, ran %v, done %v", err, r.ran, j.Done)
	}
}
