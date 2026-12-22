package vault

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/ohmlab/cli/internal/vault/vaulttest"
)

// operator returns a client holding the server's root token.
func operator(t *testing.T, s *vaulttest.Server) *Client {
	t.Helper()
	c, err := NewClient(ClientConfig{Address: s.URL})
	if err != nil {
		t.Fatal(err)
	}
	c.UseToken(s.RootToken)
	return c
}

func TestGenerateRootReturnsAWorkingToken(t *testing.T) {
	s := vaulttest.New(t, vaulttest.Options{})
	token, err := operator(t, s).GenerateRoot(t.Context(), s.UnsealKeys)
	if err != nil {
		t.Fatal(err)
	}
	c := operator(t, s)
	c.UseToken(token)
	info, err := c.LookupSelf(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(info.Policies, "root") || info.Accessor == "" {
		t.Errorf("got %+v, want a root token with an accessor", info)
	}
}

func TestGenerateRootRefusesAWrongSet(t *testing.T) {
	s := vaulttest.New(t, vaulttest.Options{})
	c := operator(t, s)
	_, err := c.GenerateRoot(t.Context(), []string{strings.Repeat("a", 66), strings.Repeat("b", 66), strings.Repeat("c", 66)})
	if !errors.Is(err, ErrShareRefused) {
		t.Fatalf("got %v, want ErrShareRefused", err)
	}
	if s.GenerateRunning() {
		t.Error("the refused attempt was left running")
	}
}

func TestGenerateRootStopsAtARunningAttempt(t *testing.T) {
	s := vaulttest.New(t, vaulttest.Options{})
	c := operator(t, s)
	if _, _, err := c.once(t.Context(), "PUT", "/v1/sys/generate-root/attempt", map[string]any{}); err != nil {
		t.Fatal(err)
	}
	_, err := c.GenerateRoot(t.Context(), s.UnsealKeys)
	if !errors.Is(err, ErrAttemptRunning) {
		t.Fatalf("got %v, want ErrAttemptRunning", err)
	}
	if !s.GenerateRunning() {
		t.Error("someone else's attempt was cancelled")
	}
}

func TestStartRekeyCancelsWhenAShareIsRefused(t *testing.T) {
	s := vaulttest.New(t, vaulttest.Options{})
	c := operator(t, s)
	wrong := []string{strings.Repeat("a", 66), strings.Repeat("b", 66), strings.Repeat("c", 66)}
	if _, err := c.StartRekey(t.Context(), wrong, 5, 3); !errors.Is(err, ErrShareRefused) {
		t.Fatalf("got %v, want ErrShareRefused", err)
	}
	if s.RekeyRunning() {
		t.Error("the refused rekey was left running")
	}
}

func TestCancelRekeySendsTheNonce(t *testing.T) {
	s := vaulttest.New(t, vaulttest.Options{})
	c := operator(t, s)
	if _, err := c.StartRekey(t.Context(), s.UnsealKeys, 5, 3); err != nil {
		t.Fatal(err)
	}
	if running, err := c.RekeyRunning(t.Context()); err != nil || !running {
		t.Fatalf("running %v, %v, want true", running, err)
	}
	if err := c.CancelRekey(t.Context()); err != nil {
		t.Fatal(err)
	}
	if running, err := c.RekeyRunning(t.Context()); err != nil || running {
		t.Errorf("running %v, %v, want false", running, err)
	}
	if err := c.CancelRekey(t.Context()); err != nil {
		t.Errorf("cancelling nothing: %v", err)
	}
}

func TestRekeyAppliesOnlyAfterVerification(t *testing.T) {
	s := vaulttest.New(t, vaulttest.Options{})
	c := operator(t, s)
	r, err := c.StartRekey(t.Context(), s.UnsealKeys, 5, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Keys) != 5 || !slices.Equal(s.LiveShares(), s.UnsealKeys) {
		t.Fatalf("got %d keys, and the old ones must stay live until verification", len(r.Keys))
	}
	if err := c.VerifyRekey(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(s.LiveShares(), r.Keys) {
		t.Error("the new keys are not live after verification")
	}
	if _, err := c.GenerateRoot(t.Context(), s.UnsealKeys); !errors.Is(err, ErrShareRefused) {
		t.Errorf("the old keys: got %v, want ErrShareRefused", err)
	}
}

func TestOtherRootTokensListsThemWithoutRevoking(t *testing.T) {
	s := vaulttest.New(t, vaulttest.Options{})
	extra := s.AddRootToken("left-behind")
	c := operator(t, s)
	others, err := c.OtherRootTokens(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(others) != 1 || others[0].DisplayName != "left-behind" || others[0].Created.IsZero() {
		t.Fatalf("got %+v, want the one other token with its creation time", others)
	}
	if !s.ValidToken(extra) {
		t.Fatal("listing revoked it")
	}
	if err := c.RevokeAccessor(t.Context(), others[0].Accessor); err != nil {
		t.Fatal(err)
	}
	if s.ValidToken(extra) {
		t.Error("it still logs in")
	}
}

func TestRevokeSelfSealStatusAndEncryptionKey(t *testing.T) {
	s := vaulttest.New(t, vaulttest.Options{})
	c := operator(t, s)
	seal, err := c.SealStatus(t.Context())
	if err != nil || seal != (SealStatus{Sealed: false, Threshold: 3, Shares: 5}) {
		t.Fatalf("got %+v, %v", seal, err)
	}
	if err := c.RotateEncryptionKey(t.Context()); err != nil || s.KeyTerm() != 2 {
		t.Fatalf("term %d, %v, want 2", s.KeyTerm(), err)
	}
	if err := c.RevokeSelf(t.Context()); err != nil || s.ValidToken(s.RootToken) {
		t.Fatalf("revoke-self: %v", err)
	}
	if _, err := c.LookupSelf(t.Context()); !errors.Is(err, ErrForbidden) {
		t.Errorf("a revoked token: got %v, want ErrForbidden", err)
	}
}

func TestAStateChangingCallIsNotRetried(t *testing.T) {
	s := vaulttest.New(t, vaulttest.Options{})
	s.Fail("sys/rekey/update", 500)
	c := operator(t, s)
	if _, err := c.StartRekey(t.Context(), s.UnsealKeys, 5, 3); err == nil {
		t.Fatal("want an error")
	}
	n := 0
	for _, call := range s.Calls() {
		if call == "PUT sys/rekey/update" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("sys/rekey/update was sent %d times, want 1", n)
	}
}

func TestErrorsCarryNoToken(t *testing.T) {
	s := vaulttest.New(t, vaulttest.Options{})
	s.Fail("sys/rotate", 500)
	err := operator(t, s).RotateEncryptionKey(t.Context())
	if err == nil || strings.Contains(err.Error(), s.RootToken) {
		t.Errorf("got %v", err)
	}
}

// A token can expire between the list and its lookup.
func TestOtherRootTokensSkipsOneThatIsGone(t *testing.T) {
	s := vaulttest.New(t, vaulttest.Options{})
	gone := s.AddRootToken("gone")
	s.AddRootToken("stays")
	s.OnAnswer = func(_, path string) {
		if path == "auth/token/accessors" {
			s.DropToken(gone)
		}
	}
	others, err := operator(t, s).OtherRootTokens(t.Context())
	if err != nil || len(others) != 1 || others[0].DisplayName != "stays" {
		t.Errorf("%+v, %v", others, err)
	}
}
