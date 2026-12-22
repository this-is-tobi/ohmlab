package rotate

// The items against a real, empty Vault (scripts/ci/cli-test-env.sh starts it
// and sets OHMLAB_TEST_VAULT_ROTATE_ADDR), with a Secret that only imitates
// the cluster's. The server is initialised here: each run needs a new one.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"slices"
	"strconv"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/this-is-tobi/ohmlab/cli/internal/vault"
)

func TestItemsAgainstVault(t *testing.T) {
	addr := os.Getenv("OHMLAB_TEST_VAULT_ROTATE_ADDR")
	if addr == "" {
		t.Skip("OHMLAB_TEST_VAULT_ROTATE_ADDR is not set")
	}
	token := ""
	put := func(path string, body, out any) int {
		t.Helper()
		b, _ := json.Marshal(body)
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodPut, addr+"/v1/"+path, bytes.NewReader(b))
		req.Header.Set("X-Vault-Token", token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
				t.Fatal(err)
			}
		}
		return resp.StatusCode
	}
	// unseal reports whether three of keys open Vault.
	unseal := func(keys []string) bool {
		t.Helper()
		var seal struct{ Sealed bool }
		status := 0
		for _, key := range keys[:3] {
			status = put("sys/unseal", map[string]any{"key": key}, &seal)
		}
		return status == http.StatusOK && !seal.Sealed
	}
	var made struct {
		Keys      []string `json:"keys"`
		RootToken string   `json:"root_token"`
	}
	if status := put("sys/init", map[string]any{"secret_shares": 5, "secret_threshold": 3}, &made); status != http.StatusOK {
		t.Fatalf("cannot initialise it: HTTP %d (the server must be empty)", status)
	}
	if !unseal(made.Keys) {
		t.Fatal("still sealed")
	}

	c := newCluster(t)
	s, err := c.kube.CoreV1().Secrets(vaultNamespace).Get(t.Context(), unsealName, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	s.Data["vault-root"] = []byte(made.RootToken)
	for i, k := range made.Keys {
		s.Data["vault-unseal-"+strconv.Itoa(i)] = []byte(k)
	}
	if _, err := c.kube.CoreV1().Secrets(vaultNamespace).Update(t.Context(), s, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	c.env.Vault = func(_ context.Context, token string) (*vault.Client, func(), error) {
		client, err := vault.NewClient(vault.ClientConfig{Address: addr})
		if err != nil {
			return nil, nil, err
		}
		client.UseToken(token)
		return client, func() {}, nil
	}
	login := func(token string) error {
		client, _, err := c.env.Vault(t.Context(), token)
		if err != nil {
			t.Fatal(err)
		}
		_, err = client.LookupSelf(t.Context())
		return err
	}

	if err := VaultRoot().Run(t.Context(), c.env); err != nil {
		t.Fatal(err)
	}
	root := c.secret(t)["vault-root"]
	if err := login(made.RootToken); !errors.Is(err, vault.ErrForbidden) {
		t.Errorf("the old root token: %v, want it refused", err)
	}
	if err := login(root); err != nil {
		t.Errorf("the stored root token: %v", err)
	}

	// Vault switches, and the Secret cannot say so: the next run sorts it out.
	c.failUpdate(2, false, conflict)
	if err := UnsealKeys().Run(t.Context(), c.env); err == nil {
		t.Fatal("the second write of the Secret did not fail")
	}
	staged := c.stored(t, "next-")
	if err := UnsealKeys().Run(t.Context(), c.env); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(c.stored(t, ""), staged) || c.staged(t) != 0 || !slices.Equal(c.stored(t, atNoon), made.Keys) {
		t.Error("the staged keys must be the ones in use, and the first ones kept")
	}
	if n := c.rootTokens(t); n != 1 {
		t.Errorf("%d root tokens, want the stored one alone", n)
	}

	token = root
	if status := put("sys/seal", nil, nil); status != http.StatusNoContent {
		t.Fatalf("seal: HTTP %d", status)
	}
	if unseal(made.Keys) {
		t.Error("the first keys still open Vault")
	}
	if !unseal(c.stored(t, "")) {
		t.Error("the stored keys do not open Vault")
	}
}
