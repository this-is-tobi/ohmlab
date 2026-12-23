package agents

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"slices"
	"strings"
	"testing"
)

const k3sIssuer = "https://kubernetes.default.svc.cluster.local"

func asJWK(t *testing.T, key crypto.PublicKey) map[string]string {
	t.Helper()
	b64 := base64.RawURLEncoding.EncodeToString
	switch k := key.(type) {
	case *rsa.PublicKey:
		return map[string]string{"kty": "RSA", "use": "sig", "n": b64(k.N.Bytes()), "e": b64(big.NewInt(int64(k.E)).Bytes())}
	case *ecdsa.PublicKey:
		point, err := k.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		half := (len(point) - 1) / 2
		return map[string]string{"kty": "EC", "use": "sig", "crv": k.Curve.Params().Name, "x": b64(point[1 : 1+half]), "y": b64(point[1+half:])}
	}
	t.Fatalf("%T", key)
	return nil
}

func pemKey(t *testing.T, key crypto.PublicKey) string {
	t.Helper()
	der, err := x509.MarshalPKIXPublicKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
}

func newKey(t *testing.T) *ecdsa.PublicKey {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return &k.PublicKey
}

// serving answers a cluster's two discovery paths.
func serving(t *testing.T, issuer string, keys ...crypto.PublicKey) func(context.Context, string) ([]byte, error) {
	t.Helper()
	set := []map[string]string{}
	for _, k := range keys {
		set = append(set, asJWK(t, k))
	}
	return func(_ context.Context, path string) ([]byte, error) {
		switch path {
		case "/.well-known/openid-configuration":
			return json.Marshal(map[string]any{"issuer": issuer, "jwks_uri": "https://10.0.0.1:6443/openid/v1/jwks"})
		case "/openid/v1/jwks":
			return json.Marshal(map[string]any{"keys": set})
		}
		return nil, errors.New("404")
	}
}

func answers(yes bool) func(context.Context, string) bool {
	return func(context.Context, string) bool { return yes }
}

func TestReadKeysGivesPEM(t *testing.T) {
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	ec384, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	all := []crypto.PublicKey{&rsaKey.PublicKey, newKey(t), &ec384.PublicKey}
	got, err := ReadKeys(t.Context(), serving(t, k3sIssuer, all...), answers(false))
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, k := range all {
		want = append(want, pemKey(t, k))
	}
	if got.Issuer != k3sIssuer || got.Published || !slices.Equal(got.PEM, want) {
		t.Errorf("got %+v, want %v", got, want)
	}
}

func TestReadKeysSaysWhatIsWrong(t *testing.T) {
	for name, tc := range map[string]struct {
		answer string
		want   string
	}{
		"no key":      {`{"keys": []}`, "no key"},
		"another kty": {`{"keys": [{"kty": "OKP", "crv": "Ed25519", "x": "AAAA"}]}`, `"OKP"`},
		"a bad curve": {`{"keys": [{"kty": "EC", "crv": "P-256", "x": "AAAA", "y": "AAAA"}]}`, "EC"},
	} {
		_, err := ReadKeys(t.Context(), func(_ context.Context, path string) ([]byte, error) {
			if path == "/openid/v1/jwks" {
				return []byte(tc.answer), nil
			}
			return []byte(`{"issuer": "` + k3sIssuer + `"}`), nil
		}, answers(false))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %s", name, err, tc.want)
		}
	}
}

func TestAPublicIssuerIsAskedForItsKeys(t *testing.T) {
	const issuer = "https://oidc.example.com/id/prod"
	got, err := ReadKeys(t.Context(), serving(t, issuer, newKey(t)), answers(true))
	if err != nil || !got.Published || got.Issuer != issuer {
		t.Errorf("got %+v and %v", got, err)
	}
}
