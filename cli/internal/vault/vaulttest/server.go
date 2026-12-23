// Package vaulttest stands in for the parts of Vault that replace its own keys
// and tokens, behaving as Vault 2.2.3 does where it matters: every call needs a
// token, a wrong set of unseal keys is refused on its last share, a rekey is
// cancelled only with its nonce, and new keys apply only once verified.
//
// It imports nothing of package vault, whose own tests use it.
package vaulttest

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// Options sizes the unseal keys.
type Options struct{ Shares, Threshold int }

// Server is one stand-in Vault.
type Server struct {
	URL string
	// RootToken and UnsealKeys are what the server started with.
	RootToken  string
	UnsealKeys []string
	// OnCall, when set, sees each request before it is answered. It runs with
	// no lock held, so it may ask the server questions.
	OnCall func(method, path string)
	// OnAnswer, when set, runs once a request took effect and before its
	// answer leaves: cancelling the caller there loses the answer.
	OnAnswer func(method, path string)

	o      Options
	mu     sync.Mutex
	calls  []string
	fail   map[string]int
	tokens map[string]token
	live   []string
	term   int

	generate *generation
	rekey    *rekey
	kv       map[string]entry
	pki      *authority
}

type token struct {
	accessor, name string
	policies       []string
	created        int64
}

type generation struct {
	nonce, otp string
	shares     []string
}

type rekey struct {
	nonce, verification string
	shares              []string
	next                []string // the new keys, once the current ones were given
	verified            []string
}

type entry struct {
	version int64
	data    map[string]any
}

// New starts a server, closed with the test.
func New(t testing.TB, o Options) *Server {
	t.Helper()
	if o.Shares == 0 {
		o.Shares, o.Threshold = 5, 3
	}
	s := &Server{o: o, fail: map[string]int{}, tokens: map[string]token{}, term: 1, kv: map[string]entry{}}
	s.live = newShares(o.Shares)
	s.UnsealKeys = slices.Clone(s.live)
	s.RootToken = s.AddRootToken("root")
	h := httptest.NewServer(s)
	t.Cleanup(h.Close)
	s.URL = h.URL
	return s
}

func random(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func newShares(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = random(33)
	}
	return out
}

// AddRootToken makes another root token and returns it.
func (s *Server) AddRootToken(name string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.addToken(name)
}

func (s *Server) addToken(name string) string {
	t := "hvs." + random(12)
	s.tokens[t] = token{accessor: random(8), name: name, policies: []string{"root"}, created: time.Now().Unix()}
	return t
}

// Calls lists the requests served, as "METHOD path".
func (s *Server) Calls() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.calls)
}

// Fail makes every request to path answer status; 0 heals it.
func (s *Server) Fail(path string, status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fail[path] = status
}

// ValidToken reports whether token still logs in.
func (s *Server) ValidToken(value string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.tokens[value]
	return ok
}

// DropToken forgets a token, as when it expires.
func (s *Server) DropToken(value string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.tokens, value)
}

// LiveShares are the unseal keys Vault takes now.
func (s *Server) LiveShares() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.live)
}

// SetLiveShares replaces them, as a rekey done elsewhere would.
func (s *Server) SetLiveShares(shares []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.live = slices.Clone(shares)
}

// RekeyRunning and GenerateRunning report a pending attempt.
func (s *Server) RekeyRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rekey != nil
}

// GenerateRunning reports a pending generate-root attempt.
func (s *Server) GenerateRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.generate != nil
}

// BeginGenerateRoot starts an attempt nobody will finish.
func (s *Server) BeginGenerateRoot() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.generate = &generation{nonce: random(8), otp: random(14)}
}

// KeyTerm counts the encryption keys: 1 at the start.
func (s *Server) KeyTerm() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term
}

// SetKV writes a KV v2 path, mount and path joined by "/".
func (s *Server) SetKV(path string, data map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.kv[path] = entry{version: s.kv[path].version + 1, data: maps.Clone(data)}
}

// KV reads a KV v2 path back.
func (s *Server) KV(path string) map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.kv[path].data)
}

type request struct {
	Key                 string         `json:"key"`
	Nonce               string         `json:"nonce"`
	Accessor            string         `json:"accessor"`
	SecretShares        int            `json:"secret_shares"`
	SecretThreshold     int            `json:"secret_threshold"`
	RequireVerification bool           `json:"require_verification"`
	Data                map[string]any `json:"data"`
	Role                string         `json:"role"`
	JWT                 string         `json:"jwt"`
	CommonName          string         `json:"common_name"`
	TTL                 string         `json:"ttl"`
	Options             struct {
		CAS int64 `json:"cas"`
	} `json:"options"`
}

// ServeHTTP lets a test serve the same Vault behind TLS of its own.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/v1/")
	if s.OnCall != nil {
		s.OnCall(r.Method, path)
	}
	s.serve(w, r, path)
	if s.OnAnswer != nil {
		s.OnAnswer(r.Method, path)
	}
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request, path string) {
	var in request
	body, _ := io.ReadAll(r.Body)
	if len(body) > 0 {
		_ = json.Unmarshal(body, &in)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, r.Method+" "+path)
	if status := s.fail[path]; status != 0 {
		reply(w, status, map[string]any{"errors": []string{"made to fail"}})
		return
	}
	if path == "sys/seal-status" {
		reply(w, http.StatusOK, map[string]any{"sealed": false, "t": s.o.Threshold, "n": s.o.Shares})
		return
	}
	if mount, ok := strings.CutPrefix(path, "auth/"); ok && strings.HasSuffix(mount, "/login") {
		s.jwtLogin(w, strings.TrimSuffix(mount, "/login"), in)
		return
	}
	caller, ok := s.tokens[r.Header.Get("X-Vault-Token")]
	if !ok {
		refuse(w, http.StatusForbidden, "permission denied")
		return
	}
	if s.agentCall(w, r.Method, path, caller, in) {
		return
	}
	switch {
	case path == "sys/generate-root/attempt" || path == "sys/generate-root/update":
		s.generateRoot(w, r.Method, path, in)
	case strings.HasPrefix(path, "sys/rekey/"):
		s.rekeying(w, r.Method, path, in)
	case path == "sys/rotate":
		s.term++
		w.WriteHeader(http.StatusNoContent)
	case strings.HasPrefix(path, "auth/token/"):
		s.tokenCall(w, r.Header.Get("X-Vault-Token"), caller, path, in)
	default:
		s.kvCall(w, r.Method, path, in)
	}
}

func (s *Server) generateRoot(w http.ResponseWriter, method, path string, in request) {
	switch {
	case path == "sys/generate-root/attempt" && method == http.MethodGet:
		out := map[string]any{"started": s.generate != nil, "required": s.o.Threshold}
		if s.generate != nil {
			out["nonce"], out["progress"] = s.generate.nonce, len(s.generate.shares)
		}
		reply(w, http.StatusOK, out)
	case path == "sys/generate-root/attempt" && method == http.MethodDelete:
		s.generate = nil
		w.WriteHeader(http.StatusNoContent)
	case path == "sys/generate-root/attempt":
		if s.generate != nil {
			refuse(w, http.StatusBadRequest, "root generation already in progress")
			return
		}
		// The token Vault hands out is XORed with the OTP, so both have one length.
		s.generate = &generation{nonce: random(8), otp: random(14)}
		reply(w, http.StatusOK, map[string]any{"started": true, "nonce": s.generate.nonce, "otp": s.generate.otp, "required": s.o.Threshold})
	default:
		g := s.generate
		if g == nil || in.Nonce != g.nonce {
			refuse(w, http.StatusBadRequest, "no root generation in progress")
			return
		}
		g.shares = append(g.shares, in.Key)
		if len(g.shares) < s.o.Threshold {
			reply(w, http.StatusOK, map[string]any{"complete": false, "progress": len(g.shares)})
			return
		}
		if !s.accepted(g.shares, s.live) {
			g.shares = nil
			refuse(w, http.StatusBadRequest, "root generation aborted")
			return
		}
		made := []byte(s.addToken("root"))
		for i := range made {
			made[i] ^= g.otp[i]
		}
		s.generate = nil
		reply(w, http.StatusOK, map[string]any{"complete": true, "encoded_token": base64.RawStdEncoding.EncodeToString(made)})
	}
}

// accepted reports whether given are distinct keys of the set.
func (s *Server) accepted(given, set []string) bool {
	seen := map[string]bool{}
	for _, k := range given {
		if seen[k] || !slices.Contains(set, k) {
			return false
		}
		seen[k] = true
	}
	return true
}

func (s *Server) rekeying(w http.ResponseWriter, method, path string, in request) {
	k := s.rekey
	switch {
	case path == "sys/rekey/init" && method == http.MethodGet:
		out := map[string]any{"started": k != nil}
		if k != nil {
			out["nonce"], out["verification_required"] = k.nonce, true
		}
		reply(w, http.StatusOK, out)
	case path == "sys/rekey/init" && method == http.MethodDelete:
		if k != nil && in.Nonce != k.nonce {
			refuse(w, http.StatusBadRequest, "failed to cancel rekey: invalid request")
			return
		}
		s.rekey = nil
		w.WriteHeader(http.StatusNoContent)
	case path == "sys/rekey/init":
		if k != nil {
			refuse(w, http.StatusBadRequest, "rekey already in progress")
			return
		}
		if in.SecretShares != s.o.Shares || in.SecretThreshold != s.o.Threshold || !in.RequireVerification {
			refuse(w, http.StatusBadRequest, "vaulttest expects the current sizes and verification")
			return
		}
		s.rekey = &rekey{nonce: random(8)}
		reply(w, http.StatusOK, map[string]any{"started": true, "nonce": s.rekey.nonce})
	case k == nil:
		refuse(w, http.StatusBadRequest, "no rekey in progress")
	case path == "sys/rekey/update":
		if in.Nonce != k.nonce {
			refuse(w, http.StatusBadRequest, "incorrect nonce")
			return
		}
		k.shares = append(k.shares, in.Key)
		if len(k.shares) < s.o.Threshold {
			reply(w, http.StatusOK, map[string]any{"complete": false})
			return
		}
		if !s.accepted(k.shares, s.live) {
			k.shares = nil
			// Unlike generate-root, a rekey answers a wrong set with a 500.
			refuse(w, http.StatusInternalServerError, "failed to read root key: invalid key: failed to decrypt keys from storage: error decrypting seal wrapped value: cipher: message authentication failed")
			return
		}
		k.next, k.verification = newShares(s.o.Shares), random(8)
		reply(w, http.StatusOK, map[string]any{"complete": true, "keys": k.next, "verification_required": true, "verification_nonce": k.verification})
	case path == "sys/rekey/verify":
		if k.next == nil || in.Nonce != k.verification {
			refuse(w, http.StatusBadRequest, "nothing to verify")
			return
		}
		k.verified = append(k.verified, in.Key)
		if len(k.verified) < s.o.Threshold {
			reply(w, http.StatusOK, map[string]any{"complete": false})
			return
		}
		if !s.accepted(k.verified, k.next) {
			k.verified = nil
			refuse(w, http.StatusBadRequest, "failed to verify the new keys")
			return
		}
		s.live, s.rekey = k.next, nil
		reply(w, http.StatusOK, map[string]any{"complete": true})
	default:
		refuse(w, http.StatusNotFound, "unsupported path")
	}
}

func info(t token) map[string]any {
	return map[string]any{"data": map[string]any{"accessor": t.accessor, "display_name": t.name, "policies": t.policies, "creation_time": t.created}}
}

func (s *Server) tokenCall(w http.ResponseWriter, value string, caller token, path string, in request) {
	switch path {
	case "auth/token/lookup-self":
		reply(w, http.StatusOK, info(caller))
	case "auth/token/revoke-self":
		delete(s.tokens, value)
		w.WriteHeader(http.StatusNoContent)
	case "auth/token/accessors":
		var keys []string
		for _, t := range s.tokens {
			keys = append(keys, t.accessor)
		}
		sort.Strings(keys)
		reply(w, http.StatusOK, map[string]any{"data": map[string]any{"keys": keys}})
	case "auth/token/lookup-accessor", "auth/token/revoke-accessor":
		for v, t := range s.tokens {
			if t.accessor != in.Accessor {
				continue
			}
			if path == "auth/token/revoke-accessor" {
				delete(s.tokens, v)
				w.WriteHeader(http.StatusNoContent)
				return
			}
			reply(w, http.StatusOK, info(t))
			return
		}
		refuse(w, http.StatusBadRequest, "invalid accessor")
	default:
		refuse(w, http.StatusNotFound, "unsupported path")
	}
}

func (s *Server) kvCall(w http.ResponseWriter, method, path string, in request) {
	mount, rest, ok := strings.Cut(path, "/data/")
	if !ok {
		refuse(w, http.StatusNotFound, "unsupported path")
		return
	}
	key := mount + "/" + rest
	e, exists := s.kv[key]
	if method == http.MethodGet {
		if !exists {
			reply(w, http.StatusNotFound, map[string]any{"errors": []string{}})
			return
		}
		reply(w, http.StatusOK, map[string]any{"data": map[string]any{"data": e.data, "metadata": map[string]any{"version": e.version}}})
		return
	}
	if in.Options.CAS != e.version {
		refuse(w, http.StatusBadRequest, "check-and-set parameter did not match the current version")
		return
	}
	s.kv[key] = entry{version: e.version + 1, data: in.Data}
	reply(w, http.StatusOK, map[string]any{"data": map[string]any{"version": e.version + 1}})
}

func reply(w http.ResponseWriter, status int, body map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func refuse(w http.ResponseWriter, status int, message string) {
	reply(w, status, map[string]any{"errors": []string{message}})
}
