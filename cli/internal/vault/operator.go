package vault

// The calls that replace Vault's own keys and tokens. Each is sent once: a
// retried one could be applied twice. No error carries a key or a token.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

var (
	// ErrShareRefused is Vault not taking a set of unseal keys.
	ErrShareRefused = errors.New("Vault refused the unseal keys")
	// ErrAttemptRunning is an attempt this client did not start.
	ErrAttemptRunning = errors.New("an attempt is already running: find out who started it")
)

// refused reports whether Vault did not take the keys given. A wrong set
// fails generate-root with a 400, but a rekey with a 500 that names the failed
// decryption (checked on 2.2.3).
func refused(status int, err error) bool {
	return status == http.StatusBadRequest || (err != nil && strings.Contains(err.Error(), "message authentication failed"))
}

// TokenInfo is a token as Vault describes it, without the token itself.
type TokenInfo struct {
	Accessor    string
	DisplayName string
	Policies    []string
	Created     time.Time
}

// Root reports whether the token carries the root policy.
func (t TokenInfo) Root() bool { return slices.Contains(t.Policies, "root") }

// SealStatus is whether Vault is sealed and how its unseal keys are split.
type SealStatus struct {
	Sealed    bool
	Threshold int
	Shares    int
}

// Rekey is new unseal keys Vault made and waits to have verified. The keys are
// hex, as bank-vaults stores them.
type Rekey struct {
	Keys              []string
	VerificationNonce string
}

// once sends one operator call, a single time.
func (c *Client) once(ctx context.Context, method, path string, body any) (int, []byte, error) {
	if c.session == nil {
		return 0, nil, errors.New("no Vault login configured")
	}
	token, err := c.session.current(ctx, false, "")
	if err != nil {
		return 0, nil, err
	}
	var payload []byte
	if body != nil {
		if payload, err = json.Marshal(body); err != nil {
			return 0, nil, fmt.Errorf("encode request: %w", err)
		}
	}
	status, reply, err := c.exchange(ctx, method, path, payload, token)
	if err != nil {
		return 0, nil, fmt.Errorf("%s %s: %w", method, path, err)
	}
	if status == http.StatusForbidden {
		return status, reply, ErrForbidden
	}
	return status, reply, nil
}

// operate sends one operator call and decodes into out what Vault answers:
// its data when it wraps one, the whole body otherwise.
func (c *Client) operate(ctx context.Context, op, method, path string, body, out any) (int, error) {
	status, reply, err := c.once(ctx, method, path, body)
	if err != nil {
		return status, fmt.Errorf("%s: %w", op, err)
	}
	if err := apiError(op, status, reply); err != nil {
		return status, err
	}
	if out == nil || len(reply) == 0 {
		return status, nil
	}
	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(reply, &envelope); err != nil {
		return status, fmt.Errorf("%s: decode reply: %w", op, err)
	}
	if len(envelope.Data) > 0 && string(envelope.Data) != "null" {
		reply = envelope.Data
	}
	if err := json.Unmarshal(reply, out); err != nil {
		return status, fmt.Errorf("%s: decode reply: %w", op, err)
	}
	return status, nil
}

type tokenReply struct {
	Accessor     string   `json:"accessor"`
	DisplayName  string   `json:"display_name"`
	Policies     []string `json:"policies"`
	CreationTime int64    `json:"creation_time"`
}

func (r tokenReply) info() TokenInfo {
	return TokenInfo{Accessor: r.Accessor, DisplayName: r.DisplayName, Policies: r.Policies, Created: time.Unix(r.CreationTime, 0).UTC()}
}

// LookupSelf describes the client's own token.
func (c *Client) LookupSelf(ctx context.Context) (TokenInfo, error) {
	var out tokenReply
	if _, err := c.operate(ctx, "look up the token", http.MethodGet, "/v1/auth/token/lookup-self", nil, &out); err != nil {
		return TokenInfo{}, err
	}
	return out.info(), nil
}

// RevokeSelf revokes the client's token, and every token made with it.
func (c *Client) RevokeSelf(ctx context.Context) error {
	_, err := c.operate(ctx, "revoke the token", http.MethodPost, "/v1/auth/token/revoke-self", nil, nil)
	return err
}

// OtherRootTokens lists every root token but the client's own.
func (c *Client) OtherRootTokens(ctx context.Context) ([]TokenInfo, error) {
	self, err := c.LookupSelf(ctx)
	if err != nil {
		return nil, err
	}
	var list struct {
		Keys []string `json:"keys"`
	}
	if _, err := c.operate(ctx, "list the tokens", http.MethodGet, "/v1/auth/token/accessors?list=true", nil, &list); err != nil {
		return nil, err
	}
	var others []TokenInfo
	for _, accessor := range list.Keys {
		if accessor == self.Accessor {
			continue
		}
		var out tokenReply
		status, err := c.operate(ctx, "look up a token", http.MethodPost, "/v1/auth/token/lookup-accessor", map[string]any{"accessor": accessor}, &out)
		if status == http.StatusBadRequest {
			continue // gone since the list
		}
		if err != nil {
			return nil, err
		}
		if info := out.info(); info.Root() {
			others = append(others, info)
		}
	}
	return others, nil
}

// RevokeAccessor revokes the token of that accessor.
func (c *Client) RevokeAccessor(ctx context.Context, accessor string) error {
	_, err := c.operate(ctx, "revoke a token", http.MethodPost, "/v1/auth/token/revoke-accessor", map[string]any{"accessor": accessor}, nil)
	return err
}

// SealStatus reads the seal.
func (c *Client) SealStatus(ctx context.Context) (SealStatus, error) {
	var out struct {
		Sealed bool `json:"sealed"`
		T      int  `json:"t"`
		N      int  `json:"n"`
	}
	if _, err := c.operate(ctx, "read the seal", http.MethodGet, "/v1/sys/seal-status", nil, &out); err != nil {
		return SealStatus{}, err
	}
	return SealStatus{Sealed: out.Sealed, Threshold: out.T, Shares: out.N}, nil
}

// cleanup bounds a cancel that must run even when the caller's context is done.
func cleanup(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
}

// neverBegan reports whether Vault answered that it did not begin an attempt:
// there is then nothing of ours to cancel. An answer that was lost says no
// such thing.
func neverBegan(status int, err error) bool { return err != nil && status != 0 }

type attempt struct {
	Started      bool   `json:"started"`
	Nonce        string `json:"nonce"`
	OTP          string `json:"otp"`
	Complete     bool   `json:"complete"`
	EncodedToken string `json:"encoded_token"`
}

// GenerateRootRunning reports whether an attempt to make a root token waits
// for unseal keys.
func (c *Client) GenerateRootRunning(ctx context.Context) (bool, error) {
	var state attempt
	_, err := c.operate(ctx, "read the root token attempt", http.MethodGet, "/v1/sys/generate-root/attempt", nil, &state)
	return state.Started, err
}

// CancelGenerateRoot drops a running attempt to make a root token.
func (c *Client) CancelGenerateRoot(ctx context.Context) error {
	_, err := c.operate(ctx, "cancel the root token attempt", http.MethodDelete, "/v1/sys/generate-root/attempt", nil, nil)
	return err
}

// GenerateRoot makes a new root token with the unseal keys, and returns it. It
// leaves no attempt behind when it fails.
func (c *Client) GenerateRoot(ctx context.Context, shares []string) (string, error) {
	const op = "make a root token"
	running, err := c.GenerateRootRunning(ctx)
	if err != nil {
		return "", err
	}
	if running {
		return "", fmt.Errorf("%s: %w", op, ErrAttemptRunning)
	}
	var started attempt
	status, err := c.operate(ctx, op, http.MethodPut, "/v1/sys/generate-root/attempt", map[string]any{}, &started)
	done := neverBegan(status, err)
	defer func() {
		if done {
			return
		}
		ctx, stop := cleanup(ctx)
		defer stop()
		_ = c.CancelGenerateRoot(ctx)
	}()
	if err != nil {
		return "", err
	}
	var last attempt
	for _, share := range shares {
		status, err := c.operate(ctx, op, http.MethodPut, "/v1/sys/generate-root/update", map[string]any{"key": share, "nonce": started.Nonce}, &last)
		if refused(status, err) {
			return "", fmt.Errorf("%w: %v", ErrShareRefused, err)
		}
		if err != nil {
			return "", err
		}
		if last.Complete {
			break
		}
	}
	if !last.Complete || last.EncodedToken == "" {
		return "", fmt.Errorf("%s: not enough unseal keys", op)
	}
	token, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(last.EncodedToken, "="))
	if err != nil || len(token) != len(started.OTP) {
		return "", fmt.Errorf("%s: cannot decode the token Vault answered", op)
	}
	for i := range token {
		token[i] ^= started.OTP[i]
	}
	done = true
	return string(token), nil
}

type rekeyReply struct {
	Started           bool     `json:"started"`
	Nonce             string   `json:"nonce"`
	Complete          bool     `json:"complete"`
	Keys              []string `json:"keys"`
	VerificationNonce string   `json:"verification_nonce"`
}

func (c *Client) rekeyState(ctx context.Context) (rekeyReply, error) {
	var out rekeyReply
	_, err := c.operate(ctx, "read the rekey", http.MethodGet, "/v1/sys/rekey/init", nil, &out)
	return out, err
}

// RekeyRunning reports whether a rekey waits for keys or for verification.
func (c *Client) RekeyRunning(ctx context.Context) (bool, error) {
	state, err := c.rekeyState(ctx)
	return state.Started, err
}

// StartRekey gives Vault the current keys and returns the new ones, which do
// nothing until VerifyRekey. It leaves no rekey behind when it fails.
func (c *Client) StartRekey(ctx context.Context, current []string, shares, threshold int) (Rekey, error) {
	const op = "rekey"
	var started rekeyReply
	in := map[string]any{"secret_shares": shares, "secret_threshold": threshold, "require_verification": true}
	status, err := c.operate(ctx, op, http.MethodPut, "/v1/sys/rekey/init", in, &started)
	done := neverBegan(status, err)
	defer func() {
		if done {
			return
		}
		ctx, stop := cleanup(ctx)
		defer stop()
		_ = c.CancelRekey(ctx)
	}()
	if err != nil {
		return Rekey{}, err
	}
	var last rekeyReply
	for _, share := range current {
		status, err := c.operate(ctx, op, http.MethodPut, "/v1/sys/rekey/update", map[string]any{"key": share, "nonce": started.Nonce}, &last)
		if refused(status, err) {
			return Rekey{}, fmt.Errorf("%w: %v", ErrShareRefused, err)
		}
		if err != nil {
			return Rekey{}, err
		}
		if last.Complete {
			break
		}
	}
	if !last.Complete || len(last.Keys) != shares || last.VerificationNonce == "" {
		return Rekey{}, fmt.Errorf("%s: Vault did not answer the new keys", op)
	}
	done = true
	return Rekey{Keys: last.Keys, VerificationNonce: last.VerificationNonce}, nil
}

// VerifyRekey gives the new keys back: Vault switches to them.
func (c *Client) VerifyRekey(ctx context.Context, r Rekey) error {
	const op = "verify the new unseal keys"
	for _, share := range r.Keys {
		var out rekeyReply
		if _, err := c.operate(ctx, op, http.MethodPut, "/v1/sys/rekey/verify", map[string]any{"key": share, "nonce": r.VerificationNonce}, &out); err != nil {
			return err
		}
		if out.Complete {
			return nil
		}
	}
	return fmt.Errorf("%s: Vault did not complete the verification", op)
}

// CancelRekey drops a running rekey; the keys in use stay. Vault ignores a
// cancel without the attempt's nonce.
func (c *Client) CancelRekey(ctx context.Context) error {
	state, err := c.rekeyState(ctx)
	if err != nil || !state.Started {
		return err
	}
	_, err = c.operate(ctx, "cancel the rekey", http.MethodDelete, "/v1/sys/rekey/init", map[string]any{"nonce": state.Nonce}, nil)
	return err
}

// RotateEncryptionKey makes a new key for what Vault writes from now on.
func (c *Client) RotateEncryptionKey(ctx context.Context) error {
	_, err := c.operate(ctx, "rotate the encryption key", http.MethodPut, "/v1/sys/rotate", nil, nil)
	return err
}
