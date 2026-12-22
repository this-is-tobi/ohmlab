package vault

// The operator calls against a real, empty Vault, at the version the toolbox
// image pins (scripts/ci/cli-test-env.sh sets OHMLAB_TEST_VAULT_EMPTY_ADDR):
// Vault changed what these calls ask for between versions, which vaulttest
// cannot notice. Where the two disagree, vaulttest is wrong. The server is
// initialised here, so each run needs a new one.

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func put(t *testing.T, addr, path string, body, out any) {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPut, addr+"/v1/"+path, bytes.NewReader(b))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%s: HTTP %d (the server must be empty)", path, resp.StatusCode)
	}
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAgainstVault(t *testing.T) {
	addr := os.Getenv("OHMLAB_TEST_VAULT_EMPTY_ADDR")
	if addr == "" {
		t.Skip("OHMLAB_TEST_VAULT_EMPTY_ADDR is not set")
	}
	for i := 0; ; i++ {
		resp, err := http.Get(addr + "/v1/sys/seal-status")
		if err == nil {
			resp.Body.Close()
			break
		}
		if i == 60 {
			t.Fatal(err)
		}
		time.Sleep(500 * time.Millisecond)
	}
	var init struct {
		Keys      []string `json:"keys"`
		RootToken string   `json:"root_token"`
	}
	put(t, addr, "sys/init", map[string]any{"secret_shares": 5, "secret_threshold": 3}, &init)
	for _, key := range init.Keys[:3] {
		put(t, addr, "sys/unseal", map[string]any{"key": key}, nil)
	}
	ctx := t.Context()
	client := func(token string) *Client {
		c, err := NewClient(ClientConfig{Address: addr})
		if err != nil {
			t.Fatal(err)
		}
		c.UseToken(token)
		return c
	}
	c := client(init.RootToken)
	wrong := []string{strings.Repeat("ab", 33), strings.Repeat("cd", 33), strings.Repeat("ef", 33)}

	seal, err := c.SealStatus(ctx)
	if err != nil || seal != (SealStatus{Threshold: 3, Shares: 5}) {
		t.Fatalf("seal: %+v, %v", seal, err)
	}

	made, err := c.GenerateRoot(ctx, init.Keys)
	if err != nil {
		t.Fatal(err)
	}
	if info, err := client(made).LookupSelf(ctx); err != nil || !info.Root() {
		t.Fatalf("the new token: %+v, %v", info, err)
	}
	if _, err := c.GenerateRoot(ctx, wrong); !errors.Is(err, ErrShareRefused) {
		t.Fatalf("a wrong set: %v", err)
	}
	// The refused attempt was cancelled: a right set works again.
	if _, err := c.GenerateRoot(ctx, init.Keys); err != nil {
		t.Fatalf("after a refused set: %v", err)
	}
	if _, _, err := c.once(ctx, http.MethodPut, "/v1/sys/generate-root/attempt", map[string]any{}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GenerateRoot(ctx, init.Keys); !errors.Is(err, ErrAttemptRunning) {
		t.Fatalf("a running attempt: %v", err)
	}
	if _, _, err := c.once(ctx, http.MethodDelete, "/v1/sys/generate-root/attempt", nil); err != nil {
		t.Fatal(err)
	}

	notRunning := func(when string) {
		if running, err := c.RekeyRunning(ctx); err != nil || running {
			t.Fatalf("%s: running %v, %v", when, running, err)
		}
	}
	if _, err := c.StartRekey(ctx, wrong, 5, 3); !errors.Is(err, ErrShareRefused) {
		t.Fatalf("a rekey with a wrong set: %v", err)
	}
	notRunning("after a refused set")
	if _, err := c.StartRekey(ctx, init.Keys, 5, 3); err != nil {
		t.Fatal(err)
	}
	if err := c.CancelRekey(ctx); err != nil {
		t.Fatal(err)
	}
	notRunning("after a cancel")

	rekey, err := c.StartRekey(ctx, init.Keys, 5, 3)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.GenerateRoot(ctx, init.Keys); err != nil {
		t.Fatalf("the old keys before verification: %v", err)
	}
	if err := c.VerifyRekey(ctx, rekey); err != nil {
		t.Fatal(err)
	}
	notRunning("after verification")
	if _, err := c.GenerateRoot(ctx, init.Keys); !errors.Is(err, ErrShareRefused) {
		t.Fatalf("the old keys after verification: %v", err)
	}
	if _, err := c.GenerateRoot(ctx, rekey.Keys); err != nil {
		t.Fatalf("the new keys: %v", err)
	}

	others, err := c.OtherRootTokens(ctx)
	if err != nil || len(others) == 0 {
		t.Fatalf("other root tokens: %d, %v", len(others), err)
	}
	for _, o := range others {
		if o.Created.IsZero() || o.Accessor == "" {
			t.Fatalf("a token without accessor or time: %+v", o)
		}
		if err := c.RevokeAccessor(ctx, o.Accessor); err != nil {
			t.Fatal(err)
		}
	}
	if left, err := c.OtherRootTokens(ctx); err != nil || len(left) != 0 {
		t.Fatalf("left: %d, %v", len(left), err)
	}
	if _, err := client(made).LookupSelf(ctx); !errors.Is(err, ErrForbidden) {
		t.Fatalf("a revoked token: %v", err)
	}

	if err := c.RotateEncryptionKey(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.RevokeSelf(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := c.LookupSelf(ctx); !errors.Is(err, ErrForbidden) {
		t.Fatalf("after revoke-self: %v", err)
	}
}
