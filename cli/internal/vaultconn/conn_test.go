package vaultconn

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http/httptest"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/this-is-tobi/ohmlab/cli/internal/tlsaudit"
	"github.com/this-is-tobi/ohmlab/cli/internal/vault/vaulttest"
)

const ns = "vault-operator-system"

// ca makes a certificate authority and a server certificate for name.
func ca(t *testing.T, name string) ([]byte, tls.Certificate) {
	t.Helper()
	key := func() *ecdsa.PrivateKey {
		k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	caKey, leafKey := key(), key()
	root := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test CA"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, KeyUsage: x509.KeyUsageCertSign, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, root, root, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	leaf := &x509.Certificate{SerialNumber: big.NewInt(2), DNSNames: []string{name}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	leafDER, err := x509.CreateCertificate(rand.Reader, leaf, root, &leafKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), tls.Certificate{Certificate: [][]byte{leafDER}, PrivateKey: leafKey}
}

func pod(name string, ready, active bool) *corev1.Pod {
	status := corev1.ConditionFalse
	if ready {
		status = corev1.ConditionTrue
	}
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name, Labels: map[string]string{"app.kubernetes.io/name": "vault", "vault-active": fmt.Sprint(active)}},
		Status:     corev1.PodStatus{Phase: corev1.PodRunning, Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: status}}},
	}
}

func caSecret(pemBytes []byte) *corev1.Secret {
	return &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: "vault-tls"}, Data: map[string][]byte{"ca.crt": pemBytes}}
}

// forwardTo forwards every pod to address and remembers what was asked.
func forwardTo(address string, asked *[]string, closed *int) tlsaudit.ForwardFunc {
	return func(_ context.Context, namespace, name string, port int32) (tlsaudit.DialFunc, func(), error) {
		*asked = append(*asked, fmt.Sprintf("%s/%s:%d", namespace, name, port))
		dial := func(ctx context.Context) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "tcp", address)
		}
		return dial, func() { *closed++ }, nil
	}
}

// tlsVault serves a stand-in Vault over TLS with a certificate for name.
func tlsVault(t *testing.T, name string) (*vaulttest.Server, []byte, string) {
	t.Helper()
	s := vaulttest.New(t, vaulttest.Options{})
	caPEM, cert := ca(t, name)
	h := httptest.NewUnstartedServer(s)
	h.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	h.StartTLS()
	t.Cleanup(h.Close)
	return s, caPEM, h.Listener.Addr().String()
}

func open(t *testing.T, address, token string, objects ...runtime.Object) (asked []string, closed int, err error) {
	t.Helper()
	client, done, err := Open(t.Context(), fake.NewClientset(objects...), forwardTo(address, &asked, &closed), ns, token)
	if err != nil {
		return asked, closed, err
	}
	_, err = client.LookupSelf(t.Context())
	done()
	return asked, closed, err
}

func TestOpenPicksTheActivePod(t *testing.T) {
	s, caPEM, addr := tlsVault(t, "vault."+ns+".svc.cluster.local")
	asked, closed, err := open(t, addr, s.RootToken, caSecret(caPEM), pod("vault-0", true, false), pod("vault-1", true, true), pod("vault-2", true, false))
	if err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 || asked[0] != ns+"/vault-1:8200" {
		t.Errorf("forwarded %v, want the active pod", asked)
	}
	if closed != 1 {
		t.Errorf("closed %d times", closed)
	}
}

func TestOpenFallsBackToAReadyPod(t *testing.T) {
	s, caPEM, addr := tlsVault(t, "vault."+ns+".svc.cluster.local")
	asked, _, err := open(t, addr, s.RootToken, caSecret(caPEM), pod("vault-0", false, false), pod("vault-1", true, false))
	if err != nil {
		t.Fatal(err)
	}
	if asked[0] != ns+"/vault-1:8200" {
		t.Errorf("forwarded %v, want the ready pod", asked)
	}
}

func TestOpenWithNoReadyPodSaysSo(t *testing.T) {
	if _, _, err := open(t, "127.0.0.1:1", "x", pod("vault-0", false, false)); err == nil {
		t.Fatal("want an error")
	}
}

func TestOpenVerifiesAgainstTheClusterCA(t *testing.T) {
	s, _, addr := tlsVault(t, "vault."+ns+".svc.cluster.local")
	other, _ := ca(t, "vault."+ns+".svc.cluster.local")
	if _, _, err := open(t, addr, s.RootToken, caSecret(other), pod("vault-0", true, true)); err == nil {
		t.Fatal("a certificate of another CA was accepted")
	}
	s2, caPEM, addr2 := tlsVault(t, "someone-else")
	if _, _, err := open(t, addr2, s2.RootToken, caSecret(caPEM), pod("vault-0", true, true)); err == nil {
		t.Fatal("a certificate for another name was accepted")
	}
}

func TestOpenUsesPlainHTTPWithoutTLS(t *testing.T) {
	s := vaulttest.New(t, vaulttest.Options{})
	if _, _, err := open(t, s.URL[len("http://"):], s.RootToken, pod("vault-0", true, true)); err != nil {
		t.Fatal(err)
	}
}
