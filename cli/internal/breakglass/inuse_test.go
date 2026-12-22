package breakglass

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"
)

// k3sServer answers as a k3s server does whose token is taken.
type k3sServer struct {
	*httptest.Server
	ca       string // what it says its CA is
	password string // the one it takes
	ready    int    // what the right one gets
	asked    int    // requests that carried a password
}

func newK3sServer(t *testing.T) *k3sServer {
	t.Helper()
	s := &k3sServer{password: "two", ready: http.StatusForbidden}
	s.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			t.Error("the kubeconfig's credentials are sent, and answer for the token")
		}
		user, password, sent := r.BasicAuth()
		if sent {
			s.asked++
		}
		switch {
		case r.URL.Path == "/cacerts" && s.ca != "":
			_, _ = w.Write([]byte(s.ca))
		case r.URL.Path == "/v1-k3s/readyz" && (user != "server" || password != s.password):
			w.WriteHeader(http.StatusUnauthorized)
		case r.URL.Path == "/v1-k3s/readyz":
			w.Header().Set("Location", "/elsewhere")
			w.WriteHeader(s.ready)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(s.Close)
	s.ca = s.pem()
	return s
}

func (s *k3sServer) pem() string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: s.Certificate().Raw}))
}

func (s *k3sServer) config() *rest.Config {
	return &rest.Config{Host: s.URL, BearerToken: "kubeconfig", TLSClientConfig: rest.TLSClientConfig{CAData: []byte(s.pem())}}
}

func (s *k3sServer) token(password string) string {
	sum := sha256.Sum256([]byte(s.pem()))
	return "K10" + hex.EncodeToString(sum[:]) + "::server:" + password
}

func TestAReplacedTokenIsToldFromTheOneInUse(t *testing.T) {
	s := newK3sServer(t)
	for _, status := range []int{http.StatusForbidden, http.StatusOK} {
		s.ready = status
		var warned []string
		check := TokenInUse(s.config(), func(m string) { warned = append(warned, m) })
		if err := check(t.Context(), s.token("two")); err != nil || len(warned) != 0 {
			t.Errorf("%d: the token in use: error %v, warnings %v", status, err, warned)
		}
		err := check(t.Context(), s.token("one"))
		if err == nil || !strings.Contains(err.Error(), "replaced") || !strings.Contains(err.Error(), "k3s-masters") {
			t.Errorf("%d: a replaced one: error %v, want one saying so and how to get the one in use", status, err)
		}
		if err != nil && strings.Contains(err.Error(), "::server:") {
			t.Error("the error holds the token")
		}
	}
}

// The password goes to nobody but a k3s server of the token's own cluster, and
// no answer is no verdict.
func TestATokenNobodyCanJudgeIsKeptWithAWarning(t *testing.T) {
	for name, tt := range map[string]struct {
		edit  func(s *k3sServer, cfg *rest.Config)
		token func(s *k3sServer) string
		asked int
	}{
		"a proxy that is not k3s": {edit: func(s *k3sServer, _ *rest.Config) { s.ca = "" }},
		"another cluster":         {edit: func(s *k3sServer, _ *rest.Config) { s.ca = strings.Replace(s.pem(), "M", "N", 1) }},
		"a certificate nobody checks": {edit: func(_ *k3sServer, cfg *rest.Config) {
			cfg.TLSClientConfig = rest.TLSClientConfig{Insecure: true}
		}},
		"a server that is down":       {edit: func(s *k3sServer, _ *rest.Config) { s.Close() }},
		"a k3s that does not answer":  {edit: func(s *k3sServer, _ *rest.Config) { s.ready = http.StatusNotFound }, asked: 1},
		"a token that names no CA":    {token: func(*k3sServer) string { return "two" }},
		"a token that names no user":  {token: func(s *k3sServer) string { return strings.Replace(s.token("two"), "server:", "", 1) }},
		"a proxy that sends you away": {edit: func(s *k3sServer, _ *rest.Config) { s.ready = http.StatusFound }, asked: 1},
	} {
		t.Run(name, func(t *testing.T) {
			s := newK3sServer(t)
			cfg, token := s.config(), s.token("two")
			if tt.edit != nil {
				tt.edit(s, cfg)
			}
			if tt.token != nil {
				token = tt.token(s)
			}
			var warned []string
			if err := TokenInUse(cfg, func(m string) { warned = append(warned, m) })(t.Context(), token); err != nil {
				t.Errorf("error %v", err)
			}
			if len(warned) != 1 || strings.Contains(warned[0], "::") {
				t.Errorf("warnings %q, want one, without the token", warned)
			}
			if s.asked != tt.asked {
				t.Errorf("the password was sent %d times, want %d", s.asked, tt.asked)
			}
		})
	}
}

func TestABundleIsRefusedWithAReplacedToken(t *testing.T) {
	file := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(file, []byte("K10abc::server:one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	o := Options{K3sTokenFile: file, InUse: func(_ context.Context, token string) error {
		if token != "K10abc::server:one" {
			t.Error("asked about something else than the token")
		}
		return errors.New("replaced since")
	}}
	_, err := Collect(t.Context(), fake.NewClientset(unsealSecret("vault-root", "vault-unseal-0")), "lab", o)
	if err == nil || !strings.Contains(err.Error(), "replaced since") || !strings.Contains(err.Error(), file) {
		t.Errorf("error %v, want one naming the file", err)
	}
	o.K3sTokenFile, o.NoK3s = "", true
	if _, err := Collect(t.Context(), fake.NewClientset(unsealSecret("vault-root", "vault-unseal-0")), "lab", o); err != nil {
		t.Errorf("with no token there is nothing to ask: %v", err)
	}
}
