package vault

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/ohmlab/cli/internal/vault/vaulttest"
)

// visitor returns a client that logs in to the cluster's own mount with jwt.
func visitor(t *testing.T, s *vaulttest.Server, cluster, jwt string) *Client {
	t.Helper()
	c, err := NewClient(ClientConfig{Address: s.URL})
	if err != nil {
		t.Fatal(err)
	}
	c.UseJWTLogin("jwt-agent-"+cluster, "argocd-agent", jwt)
	return c
}

func TestAClusterGetsACertificateInItsOwnName(t *testing.T) {
	s := vaulttest.New(t, vaulttest.Options{})
	s.AddAgentCluster(t, "prod")
	s.AddAgentCluster(t, "prod-eu")
	s.AcceptJWT("jwt-agent-prod", "a-token")
	c := visitor(t, s, "prod", "a-token")

	got, err := c.IssueCertificate(t.Context(), vaulttest.AgentsMount, "prod", "prod", 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	pair, err := tls.X509KeyPair([]byte(got.Certificate), []byte(got.PrivateKey))
	if err != nil {
		t.Fatalf("the certificate and its key do not match: %v", err)
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	if left := time.Until(leaf.NotAfter); leaf.Subject.CommonName != "prod" || left > 24*time.Hour || left < 23*time.Hour {
		t.Errorf("got %s for %s, want prod for 24h", leaf.Subject.CommonName, left)
	}
	if b, _ := pem.Decode([]byte(got.IssuingCA)); b == nil {
		t.Error("no CA came with it")
	}

	if _, err := c.IssueCertificate(t.Context(), vaulttest.AgentsMount, "prod-eu", "prod-eu", time.Hour); !errors.Is(err, ErrForbidden) {
		t.Errorf("another cluster's role: got %v, want ErrForbidden", err)
	}
	if _, err := c.IssueCertificate(t.Context(), vaulttest.AgentsMount, "prod", "prod-eu", time.Hour); err == nil || !strings.Contains(err.Error(), "not allowed by this role") {
		t.Errorf("another cluster's name: got %v", err)
	}
}

func TestALoginVaultRefusesSaysWhyAndNotTheToken(t *testing.T) {
	s := vaulttest.New(t, vaulttest.Options{})
	s.AddAgentCluster(t, "prod")
	for cluster, want := range map[string]string{"prod": "no known key", "ghost": "permission denied"} {
		_, err := visitor(t, s, cluster, "secret-token").IssueCertificate(t.Context(), vaulttest.AgentsMount, cluster, cluster, time.Hour)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", cluster, err, want)
		}
		if err != nil && strings.Contains(err.Error(), "secret-token") {
			t.Errorf("%s: the error carries the token", cluster)
		}
	}
}

func TestIssuedCertificatesListsThemAll(t *testing.T) {
	s := vaulttest.New(t, vaulttest.Options{})
	c := operator(t, s)
	none, err := c.IssuedCertificates(t.Context(), vaulttest.AgentsMount)
	if err != nil || len(none) != 0 {
		t.Fatalf("without the mount: got %d and %v", len(none), err)
	}
	s.AddAgentCluster(t, "prod")
	s.IssueFor(t, "prod", time.Hour)
	s.IssueFor(t, "prod", time.Hour)
	all, err := c.IssuedCertificates(t.Context(), vaulttest.AgentsMount)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]int{}
	for _, cert := range all {
		names[cert.Subject.CommonName]++
	}
	if names["prod"] != 2 || names["argocd-agents"] != 1 {
		t.Errorf("got %v", names)
	}
}

func TestAListCutShortIsAnError(t *testing.T) {
	s := vaulttest.New(t, vaulttest.Options{})
	s.AddAgentCluster(t, "prod")
	cert := s.IssueFor(t, "prod", time.Hour)
	s.Fail(vaulttest.AgentsMount+"/cert/"+SerialNumber(cert), 400)
	if _, err := operator(t, s).IssuedCertificates(t.Context(), vaulttest.AgentsMount); err == nil {
		t.Error("a certificate that cannot be read was left out without a word")
	}
}

func TestWhatAClusterHasIsDeletedOnceAndForAll(t *testing.T) {
	s := vaulttest.New(t, vaulttest.Options{})
	s.AddAgentCluster(t, "prod")
	s.AddAgentCluster(t, "prod-eu")
	c := operator(t, s)
	has := func() (auth, role bool) {
		t.Helper()
		auths, err := c.Auths(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		role, err = c.HasPKIRole(t.Context(), vaulttest.AgentsMount, "prod")
		if err != nil {
			t.Fatal(err)
		}
		return slices.Contains(auths, "jwt-agent-prod"), role
	}
	if auth, role := has(); !auth || !role {
		t.Fatalf("before: login %v, role %v", auth, role)
	}
	for range 2 {
		for _, err := range []error{c.DisableAuth(t.Context(), "jwt-agent-prod"), c.DeletePKIRole(t.Context(), vaulttest.AgentsMount, "prod"), c.DeletePolicy(t.Context(), "argocd-agent-prod")} {
			if err != nil {
				t.Fatal(err)
			}
		}
		if auth, role := has(); auth || role {
			t.Errorf("after: login %v, role %v", auth, role)
		}
	}
	left := s.AgentClusters()
	if len(left["prod"]) != 0 || len(left["prod-eu"]) != 3 {
		t.Errorf("left: %v", left)
	}
}
