package vaulttest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// AgentsMount is where the CA of the Argo CD agents is.
const AgentsMount = "pki-agents"

// authority is the agents' CA and what Vault holds for each cluster. Its
// answers are those of Vault 2.2.3.
type authority struct {
	key    *ecdsa.PrivateKey
	cert   *x509.Certificate
	issued []*x509.Certificate
	roles  map[string]bool
	// logins are the JWTs each auth mount takes; its role is argocd-agent.
	logins   map[string][]string
	policies map[string]bool
}

// AddAgentCluster configures what the vault-operator chart does for an agent
// cluster: its login, its role of the CA and its policy.
func (s *Server) AddAgentCluster(t testing.TB, name string) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pki == nil {
		s.pki = &authority{roles: map[string]bool{}, logins: map[string][]string{}, policies: map[string]bool{}}
		s.pki.newCA(t)
	}
	s.pki.roles[name] = true
	s.pki.policies["argocd-agent-"+name] = true
	s.pki.logins["jwt-agent-"+name] = []string{}
}

// NewCA replaces the agents' CA, as a new Vault would have another.
func (s *Server) NewCA(t testing.TB) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pki.newCA(t)
}

// AcceptJWT makes the login of mount take jwt.
func (s *Server) AcceptJWT(mount, jwt string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pki.logins[mount] = append(s.pki.logins[mount], jwt)
}

// AgentClusters lists what is left of each cluster: login, role, policy.
func (s *Server) AgentClusters() map[string][]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string][]string{}
	for mount := range s.pki.logins {
		name := strings.TrimPrefix(mount, "jwt-agent-")
		out[name] = append(out[name], "login")
	}
	for name := range s.pki.roles {
		out[name] = append(out[name], "role")
	}
	for policy := range s.pki.policies {
		name := strings.TrimPrefix(policy, "argocd-agent-")
		out[name] = append(out[name], "policy")
	}
	return out
}

// IssueFor issues a client certificate for name, as VSO gets one.
func (s *Server) IssueFor(t testing.TB, name string, ttl time.Duration) *x509.Certificate {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	c, _, err := s.pki.issue(name, time.Now(), ttl)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (a *authority) newCA(t testing.TB) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: serial(), Subject: pkix.Name{CommonName: "argocd-agents"}, NotBefore: time.Now().Add(-time.Minute),
		NotAfter: time.Now().Add(87600 * time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	if a.cert, err = x509.ParseCertificate(der); err != nil {
		t.Fatal(err)
	}
	a.key = key
	// The engine lists its CA with the rest.
	a.issued = append(a.issued, a.cert)
}

func serial() *big.Int {
	b := make([]byte, 20)
	_, _ = rand.Read(b)
	b[0] = b[0]&0x7f | 1
	return new(big.Int).SetBytes(b)
}

func (a *authority) issue(name string, now time.Time, ttl time.Duration) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	tmpl := &x509.Certificate{SerialNumber: serial(), Subject: pkix.Name{CommonName: name}, NotBefore: now.Add(-30 * time.Second), NotAfter: now.Add(ttl),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, a.cert, &key.PublicKey, a.key)
	if err != nil {
		return nil, nil, err
	}
	c, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, err
	}
	a.issued = append(a.issued, c)
	return c, key, nil
}

func colons(n *big.Int) string {
	h := hex.EncodeToString(n.Bytes())
	var parts []string
	for i := 0; i < len(h); i += 2 {
		parts = append(parts, h[i:i+2])
	}
	return strings.Join(parts, ":")
}

func pemOf(kind string, der []byte) string {
	return strings.TrimSpace(string(pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der})))
}

// jwtLogin answers auth/<mount>/login, which needs no token.
func (s *Server) jwtLogin(w http.ResponseWriter, mount string, in request) {
	if s.pki == nil || s.pki.logins[mount] == nil {
		refuse(w, http.StatusForbidden, "permission denied")
		return
	}
	if in.Role != "argocd-agent" {
		refuse(w, http.StatusBadRequest, `role "`+in.Role+`" could not be found`)
		return
	}
	if !slices.Contains(s.pki.logins[mount], in.JWT) {
		refuse(w, http.StatusBadRequest, "error validating token: error verifying token signature: no known key successfully validated the token signature")
		return
	}
	value := "hvs." + random(12)
	s.tokens[value] = token{accessor: random(8), name: mount, policies: []string{"default", "argocd-agent-" + strings.TrimPrefix(mount, "jwt-agent-")}, created: time.Now().Unix()}
	reply(w, http.StatusOK, map[string]any{"auth": map[string]any{"client_token": value, "lease_duration": 3600}})
}

// agentCall answers the calls on the agents' CA, their logins and policies. It
// reports false for any other path.
func (s *Server) agentCall(w http.ResponseWriter, method, path string, caller token, in request) bool {
	root := slices.Contains(caller.policies, "root")
	mount, rest, _ := strings.Cut(path, "/")
	policy, isPolicy := strings.CutPrefix(path, "sys/policies/acl/")
	auth, isAuth := strings.CutPrefix(path, "sys/auth/")
	switch {
	case mount != AgentsMount && path != "sys/auth" && !isPolicy && !isAuth:
		return false
	case !root && (s.pki == nil || !strings.HasPrefix(rest, "issue/") || !slices.Contains(caller.policies, "argocd-agent-"+strings.TrimPrefix(rest, "issue/"))):
		refuse(w, http.StatusForbidden, "1 error occurred:\n\t* permission denied\n\n")
	case path == "sys/auth":
		mounts := map[string]any{"token/": map[string]any{"type": "token"}}
		if s.pki != nil {
			for name := range s.pki.logins {
				mounts[name+"/"] = map[string]any{"type": "jwt"}
			}
		}
		reply(w, http.StatusOK, map[string]any{"data": mounts})
	case s.pki == nil && mount == AgentsMount && method != http.MethodDelete:
		refuse(w, http.StatusNotFound, `no handler for route "`+path+`". route entry not found.`)
	case method == http.MethodDelete:
		if s.pki != nil {
			delete(s.pki.policies, policy)
			delete(s.pki.logins, auth)
			delete(s.pki.roles, strings.TrimPrefix(rest, "roles/"))
		}
		w.WriteHeader(http.StatusNoContent)
	case strings.HasPrefix(rest, "roles/") && s.pki.roles[strings.TrimPrefix(rest, "roles/")]:
		reply(w, http.StatusOK, map[string]any{"data": map[string]any{"max_ttl": 1209600}})
	case strings.HasPrefix(rest, "issue/"):
		s.issueCall(w, strings.TrimPrefix(rest, "issue/"), in)
	case rest == "certs" && len(s.pki.issued) > 0:
		var keys []string
		for _, c := range s.pki.issued {
			keys = append(keys, colons(c.SerialNumber))
		}
		reply(w, http.StatusOK, map[string]any{"data": map[string]any{"keys": keys}})
	case strings.HasPrefix(rest, "cert/"):
		for _, c := range s.pki.issued {
			if colons(c.SerialNumber) == strings.TrimPrefix(rest, "cert/") {
				reply(w, http.StatusOK, map[string]any{"data": map[string]any{"certificate": pemOf("CERTIFICATE", c.Raw), "revocation_time": 0}})
				return true
			}
		}
		reply(w, http.StatusNotFound, map[string]any{"errors": []string{}})
	default:
		reply(w, http.StatusNotFound, map[string]any{"errors": []string{}})
	}
	return true
}

func (s *Server) issueCall(w http.ResponseWriter, role string, in request) {
	if !s.pki.roles[role] {
		refuse(w, http.StatusBadRequest, "unknown role: "+role)
		return
	}
	if in.CommonName != role {
		refuse(w, http.StatusBadRequest, "common name "+in.CommonName+" not allowed by this role")
		return
	}
	ttl, err := time.ParseDuration(in.TTL)
	if err != nil {
		refuse(w, http.StatusBadRequest, "bad ttl")
		return
	}
	c, key, err := s.pki.issue(role, time.Now(), ttl)
	if err != nil {
		refuse(w, http.StatusInternalServerError, "issue failed")
		return
	}
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		refuse(w, http.StatusInternalServerError, "issue failed")
		return
	}
	reply(w, http.StatusOK, map[string]any{"data": map[string]any{"certificate": pemOf("CERTIFICATE", c.Raw), "private_key": pemOf("EC PRIVATE KEY", der),
		"issuing_ca": pemOf("CERTIFICATE", s.pki.cert.Raw), "serial_number": colons(c.SerialNumber)}})
}
