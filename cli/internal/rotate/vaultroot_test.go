package rotate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/this-is-tobi/ohmlab/cli/internal/vault"
	"github.com/this-is-tobi/ohmlab/cli/internal/vault/vaulttest"
)

// cluster is a Vault with the Secret bank-vaults keeps for it.
type cluster struct {
	*vaulttest.Server
	env  Env
	kube *fake.Clientset
	out  *bytes.Buffer
	jobs []*batchv1.Job

	answers string // what the operator types
	secrets []string
}

func newCluster(t *testing.T) *cluster {
	t.Helper()
	s := vaulttest.New(t, vaulttest.Options{})
	data := map[string][]byte{"vault-root": []byte(s.RootToken), "vault-test": []byte("vault-test")}
	for i, k := range s.UnsealKeys {
		data["vault-unseal-"+strconv.Itoa(i)] = []byte(k)
	}
	kube := fake.NewClientset(&corev1.Secret{ObjectMeta: metav1.ObjectMeta{Namespace: vaultNamespace, Name: unsealName, ResourceVersion: "1"}, Data: data})
	// The fake takes any write; an API server refuses one made from an older read.
	kube.PrependReactor("update", "secrets", func(a k8stesting.Action) (bool, runtime.Object, error) {
		u := a.(k8stesting.UpdateAction)
		s := u.GetObject().(*corev1.Secret).DeepCopy()
		o, err := kube.Tracker().Get(u.GetResource(), s.Namespace, s.Name)
		if err != nil {
			return true, nil, err
		}
		now := o.(*corev1.Secret).ResourceVersion
		if s.ResourceVersion != now {
			return true, nil, conflict
		}
		n, _ := strconv.Atoi(now)
		s.ResourceVersion = strconv.Itoa(n + 1)
		return true, s, kube.Tracker().Update(u.GetResource(), s, s.Namespace)
	})
	env, out := screen()
	env.Kube = kube
	env.Vault = func(_ context.Context, token string) (*vault.Client, func(), error) {
		c, err := vault.NewClient(vault.ClientConfig{Address: s.URL})
		if err != nil {
			return nil, nil, err
		}
		c.UseToken(token)
		return c, func() {}, nil
	}
	return &cluster{Server: s, env: env, kube: kube, out: out}
}

// someoneWrites sets a key of the Secret, as another writer would.
func (c *cluster) someoneWrites(t *testing.T, key, value string) {
	t.Helper()
	secrets := c.kube.CoreV1().Secrets(vaultNamespace)
	s, err := secrets.Get(context.Background(), unsealName, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	s.Data[key] = []byte(value)
	if _, err := secrets.Update(context.Background(), s, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
}

func (c *cluster) secret(t *testing.T) map[string]string {
	t.Helper()
	s, err := c.kube.CoreV1().Secrets(vaultNamespace).Get(context.Background(), unsealName, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for k, v := range s.Data {
		out[k] = string(v)
	}
	return out
}

// failUpdate makes the Secret's nth update (from 1) fail. When applied, the
// write lands all the same, as when its answer is lost.
func (c *cluster) failUpdate(nth int, applied bool, err error) {
	n := 0
	c.kube.PrependReactor("update", "secrets", func(a k8stesting.Action) (bool, runtime.Object, error) {
		if n++; n != nth {
			return false, nil, nil
		}
		if applied {
			u := a.(k8stesting.UpdateAction)
			if err := c.kube.Tracker().Update(u.GetResource(), u.GetObject(), u.GetNamespace()); err != nil {
				return true, nil, err
			}
		}
		return true, nil, err
	})
}

var conflict = apierrors.NewConflict(schema.GroupResource{Resource: "secrets"}, unsealName, errors.New("changed"))

func TestVaultRootStoresTheNewTokenBeforeRevoking(t *testing.T) {
	c := newCluster(t)
	stored := ""
	c.OnCall = func(_, path string) {
		if path == "auth/token/revoke-self" && stored == "" {
			stored = c.secret(t)["vault-root"]
		}
	}
	if err := VaultRoot().Run(t.Context(), c.env); err != nil {
		t.Fatal(err)
	}
	if stored == "" || stored == c.RootToken {
		t.Error("the old token was revoked before the new one was stored")
	}
	if c.ValidToken(c.RootToken) {
		t.Error("the old token still works")
	}
	if now := c.secret(t); !c.ValidToken(now["vault-root"]) || now["vault-test"] != "vault-test" {
		t.Error("the Secret holds no working token, or lost a key")
	}
}

func TestVaultRootKeepsTheOldTokenWhenTheSecretCannotBeWritten(t *testing.T) {
	c := newCluster(t)
	c.failUpdate(1, false, conflict)
	if err := VaultRoot().Run(t.Context(), c.env); err == nil {
		t.Fatal("no error")
	}
	if slices.Contains(c.Calls(), "POST auth/token/revoke-self") || !c.ValidToken(c.RootToken) {
		t.Error("the old token was revoked")
	}
	if n := c.rootTokens(t); n != 1 {
		t.Errorf("%d root tokens, want the old one alone: the new one is stored nowhere", n)
	}
}

// The answer to the write is lost, but the write is there: revoking the new
// token would leave the Secret with a dead one.
func TestVaultRootGoesOnWhenTheWriteLandedAnyway(t *testing.T) {
	c := newCluster(t)
	c.failUpdate(1, true, errors.New("connection reset"))
	if err := VaultRoot().Run(t.Context(), c.env); err != nil {
		t.Fatal(err)
	}
	if !c.ValidToken(c.secret(t)["vault-root"]) || c.ValidToken(c.RootToken) {
		t.Error("the Secret's token must work, and the old one must not")
	}
}

func (c *cluster) rootTokens(t *testing.T) int {
	t.Helper()
	client, stop, err := c.env.Vault(t.Context(), c.secret(t)["vault-root"])
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	others, err := client.OtherRootTokens(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return len(others) + 1
}

// A run that stored the new token but could not revoke the leaked one must not
// leave it working once it is run again.
func TestVaultRootRevokesWhatAnEarlierRunLeft(t *testing.T) {
	c := newCluster(t)
	c.Fail("auth/token/revoke-self", http.StatusInternalServerError)
	err := VaultRoot().Run(t.Context(), c.env)
	if err == nil || !strings.Contains(err.Error(), "still works") {
		t.Fatalf("error %v, want one saying the old token still works", err)
	}
	c.Fail("auth/token/revoke-self", 0)
	if err := VaultRoot().Run(t.Context(), c.env); err != nil {
		t.Fatal(err)
	}
	if c.ValidToken(c.RootToken) {
		t.Error("the leaked token still works")
	}
	if n := c.rootTokens(t); n != 1 {
		t.Errorf("%d root tokens, want 1", n)
	}
}

func TestVaultRootReportsOtherRootTokens(t *testing.T) {
	c := newCluster(t)
	other := c.AddRootToken("forgotten")
	if err := VaultRoot().Run(t.Context(), c.env); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(c.out.String(), "forgotten") {
		t.Errorf("the other root token is not reported:\n%s", c.out)
	}
	if !c.ValidToken(other) {
		t.Error("a token this run did not make was revoked")
	}
}

func TestVaultRootNeedsAWorkingRootToken(t *testing.T) {
	c := newCluster(t)
	s, _ := c.kube.CoreV1().Secrets(vaultNamespace).Get(t.Context(), unsealName, metav1.GetOptions{})
	s.Data["vault-root"] = []byte("hvs.gone")
	if _, err := c.kube.CoreV1().Secrets(vaultNamespace).Update(t.Context(), s, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := VaultRoot().Run(t.Context(), c.env); err == nil {
		t.Fatal("no error")
	}
	if slices.Contains(c.Calls(), "PUT sys/generate-root/attempt") {
		t.Error("it started making a token")
	}
}

func TestVaultRootDescribesWithoutChanging(t *testing.T) {
	c := newCluster(t)
	steps, err := VaultRoot().Describe(t.Context(), c.env)
	if err != nil || len(steps) == 0 {
		t.Fatalf("%v, %v", steps, err)
	}
	for _, call := range c.Calls() {
		if !strings.HasPrefix(call, "GET ") {
			t.Errorf("a description sent %s", call)
		}
	}
}

func TestVaultRootPrintsNoToken(t *testing.T) {
	c := newCluster(t)
	err := VaultRoot().Run(t.Context(), c.env)
	fresh := c.secret(t)["vault-root"]
	c.failUpdate(1, false, conflict)
	again := VaultRoot().Run(t.Context(), c.env)
	said := fmt.Sprint(c.out.String(), err, again)
	for _, token := range append([]string{c.RootToken, fresh}, c.UnsealKeys...) {
		if strings.Contains(said, token) {
			t.Errorf("a secret value is printed:\n%s", said)
		}
	}
}
