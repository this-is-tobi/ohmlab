package rotate

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// stored are the unseal keys the Secret holds under prefix, in order.
func (c *cluster) stored(t *testing.T, prefix string) []string {
	t.Helper()
	data, out := c.secret(t), []string{}
	for i := 0; ; i++ {
		v, ok := data[prefix+"vault-unseal-"+strconv.Itoa(i)]
		if !ok {
			return out
		}
		out = append(out, v)
	}
}

// staged counts the keys that wait for Vault to switch to them.
func (c *cluster) staged(t *testing.T) int { return len(c.stored(t, "next-")) }

const atNoon = "previous-20261222T120000Z-"

func sameKeys(a, b []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}

func TestUnsealKeysRotates(t *testing.T) {
	c := newCluster(t)
	if err := UnsealKeys().Run(t.Context(), c.env); err != nil {
		t.Fatal(err)
	}
	now := c.stored(t, "")
	if !sameKeys(now, c.LiveShares()) || sameKeys(now, c.UnsealKeys) {
		t.Error("the Secret must hold the new keys, and Vault take them only")
	}
	if !slices.Equal(c.stored(t, atNoon), c.UnsealKeys) {
		t.Error("the keys older backups need are not kept")
	}
	if n := c.staged(t); n != 0 {
		t.Errorf("%d keys are still staged", n)
	}
	if c.KeyTerm() != 2 {
		t.Error("the encryption key was not rotated")
	}
	if n := c.rootTokens(t); n != 1 {
		t.Errorf("%d root tokens: the one made to test the keys must be revoked", n)
	}
	if data := c.secret(t); data["vault-root"] != c.RootToken || data["vault-test"] != "vault-test" {
		t.Error("another key of the Secret changed")
	}
}

// The new keys must be in the Secret before Vault switches to them: a stop in
// between would otherwise lose the only keys that open Vault.
func TestTheNewKeysAreStoredBeforeVaultSwitches(t *testing.T) {
	c := newCluster(t)
	staged := -1
	c.OnCall = func(_, path string) {
		if path == "sys/rekey/verify" && staged < 0 {
			staged = c.staged(t)
		}
	}
	if err := UnsealKeys().Run(t.Context(), c.env); err != nil {
		t.Fatal(err)
	}
	if staged != 5 {
		t.Errorf("%d keys staged when Vault was about to switch, want 5", staged)
	}
}

func TestARunStoppedAfterVerificationKeepsTheNewKeys(t *testing.T) {
	c := newCluster(t)
	c.failUpdate(2, false, conflict)
	err := UnsealKeys().Run(t.Context(), c.env)
	if err == nil || !strings.Contains(err.Error(), "--resume") {
		t.Fatalf("error %v, want one naming --resume", err)
	}
	live := c.LiveShares()
	if !sameKeys(c.stored(t, "next-"), live) {
		t.Fatal("the keys Vault takes are not in the Secret")
	}
	if err := UnsealKeys().Run(t.Context(), c.env); err != nil {
		t.Fatal(err)
	}
	if !sameKeys(c.stored(t, ""), live) || !sameKeys(c.LiveShares(), live) {
		t.Error("the second run must keep the keys Vault already takes")
	}
	if !slices.Equal(c.stored(t, atNoon), c.UnsealKeys) || c.staged(t) != 0 {
		t.Error("the old keys must be kept as previous ones, and nothing left staged")
	}
	if c.KeyTerm() != 2 {
		t.Error("the encryption key was not rotated")
	}
}

func TestStagedKeysThatNeverWentLiveAreDropped(t *testing.T) {
	c := newCluster(t)
	c.Fail("sys/rekey/verify", http.StatusInternalServerError)
	if err := UnsealKeys().Run(t.Context(), c.env); err == nil {
		t.Fatal("no error")
	}
	never := c.stored(t, "next-")
	if len(never) != 5 || !sameKeys(c.LiveShares(), c.UnsealKeys) {
		t.Fatal("the test needs staged keys that Vault does not take")
	}
	c.Fail("sys/rekey/verify", 0)
	if err := UnsealKeys().Run(t.Context(), c.env); err != nil {
		t.Fatal(err)
	}
	if now := c.stored(t, ""); !sameKeys(now, c.LiveShares()) || sameKeys(now, c.UnsealKeys) || sameKeys(now, never) {
		t.Error("the second run must end with keys of its own")
	}
	if !slices.Equal(c.stored(t, atNoon), c.UnsealKeys) || c.staged(t) != 0 {
		t.Error("only the keys that were in use are previous ones")
	}
}

func TestAConflictWhileStagingCancelsTheRekey(t *testing.T) {
	c := newCluster(t)
	c.failUpdate(1, false, conflict)
	if err := UnsealKeys().Run(t.Context(), c.env); err == nil {
		t.Fatal("no error")
	}
	if c.RekeyRunning() {
		t.Error("a rekey is left behind")
	}
	if !sameKeys(c.LiveShares(), c.UnsealKeys) || !slices.Equal(c.stored(t, ""), c.UnsealKeys) || c.staged(t) != 0 {
		t.Error("the keys changed")
	}
}

func TestNeitherSetAcceptedChangesNothing(t *testing.T) {
	c := newCluster(t)
	s, err := c.kube.CoreV1().Secrets(vaultNamespace).Get(t.Context(), unsealName, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for i := range 5 {
		s.Data["next-vault-unseal-"+strconv.Itoa(i)] = []byte("aa" + strconv.Itoa(i))
	}
	if _, err := c.kube.CoreV1().Secrets(vaultNamespace).Update(t.Context(), s, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	c.SetLiveShares([]string{"b0", "b1", "b2", "b3", "b4"})
	before := c.secret(t)
	err = UnsealKeys().Run(t.Context(), c.env)
	if err == nil || !strings.Contains(err.Error(), "do not restart") {
		t.Errorf("error %v, want one saying not to restart Vault", err)
	}
	after := c.secret(t)
	for k, v := range before {
		if after[k] != v {
			t.Errorf("%s changed", k)
		}
	}
	if len(after) != len(before) || c.GenerateRunning() {
		t.Error("something is left behind")
	}
}

func TestARekeySomeoneElseRunsIsLeftAlone(t *testing.T) {
	c := newCluster(t)
	client, stop, err := c.env.Vault(t.Context(), c.RootToken)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if _, err := client.StartRekey(t.Context(), c.UnsealKeys, 5, 3); err != nil {
		t.Fatal(err)
	}
	if err := UnsealKeys().Run(t.Context(), c.env); err == nil {
		t.Fatal("no error")
	}
	if !c.RekeyRunning() || !sameKeys(c.LiveShares(), c.UnsealKeys) {
		t.Error("the running rekey was touched")
	}
}

// Fewer keys in the Secret than Vault has means it is not the full record.
func TestASecretWithoutEveryKeyIsRefused(t *testing.T) {
	c := newCluster(t)
	s, _ := c.kube.CoreV1().Secrets(vaultNamespace).Get(t.Context(), unsealName, metav1.GetOptions{})
	delete(s.Data, "vault-unseal-4")
	if _, err := c.kube.CoreV1().Secrets(vaultNamespace).Update(t.Context(), s, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := UnsealKeys().Run(t.Context(), c.env); err == nil || c.RekeyRunning() {
		t.Errorf("error %v, want a refusal before any rekey", err)
	}
}

func TestOlderKeySetsAreKeptUntilTheyExpire(t *testing.T) {
	c := newCluster(t)
	at := noon
	c.env.Now = func() time.Time { return at }
	run := func() {
		t.Helper()
		if err := UnsealKeys().Run(t.Context(), c.env); err != nil {
			t.Fatal(err)
		}
	}
	run()
	second := c.stored(t, "")
	at = noon.Add(24 * time.Hour)
	run()
	if !slices.Equal(c.stored(t, atNoon), c.UnsealKeys) || !slices.Equal(c.stored(t, "previous-20261223T120000Z-"), second) {
		t.Fatal("two rotations must keep two sets")
	}
	at = noon.Add(60*24*time.Hour + time.Minute)
	run()
	if len(c.stored(t, atNoon)) != 0 {
		t.Error("a set older than 60 days is still there")
	}
	if !slices.Equal(c.stored(t, "previous-20261223T120000Z-"), second) {
		t.Error("a set of 59 days is gone")
	}
}

func TestUnsealKeysPrintsNoKey(t *testing.T) {
	c := newCluster(t)
	c.failUpdate(2, false, conflict)
	first := UnsealKeys().Run(t.Context(), c.env)
	second := UnsealKeys().Run(t.Context(), c.env)
	if first == nil || second != nil {
		t.Fatalf("%v, %v", first, second)
	}
	said := c.out.String() + first.Error()
	for k, v := range c.secret(t) {
		if k != "vault-test" && strings.Contains(said, v) {
			t.Errorf("the value of %s is printed:\n%s", k, said)
		}
	}
}

func TestUnsealKeysDescribesWithoutChanging(t *testing.T) {
	c := newCluster(t)
	steps, err := UnsealKeys().Describe(t.Context(), c.env)
	if err != nil || len(steps) == 0 {
		t.Fatalf("%v, %v", steps, err)
	}
	for _, call := range c.Calls() {
		if !strings.HasPrefix(call, "GET ") {
			t.Errorf("a description sent %s", call)
		}
	}
}
