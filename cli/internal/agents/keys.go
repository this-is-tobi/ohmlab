package agents

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// defaultIssuer is the issuer Vault's configuration takes for pinned keys that
// name none: the one k3s and kubeadm give every cluster.
const defaultIssuer = "https://kubernetes.default.svc.cluster.local"

// discovery is where an issuer says who it is.
const discovery = "/.well-known/openid-configuration"

// Keys are what a cluster signs its service accounts' tokens with.
type Keys struct {
	Issuer string
	// Published is an issuer that serves its keys to everyone, as a managed
	// cluster's does: Vault follows them there. The others have to be pinned.
	Published bool
	PEM       []string
}

// ReadKeys asks a cluster for its issuer and its public keys. get reads a path
// of its API, published says whether an issuer answers from outside.
func ReadKeys(ctx context.Context, get func(ctx context.Context, path string) ([]byte, error), published func(ctx context.Context, issuer string) bool) (Keys, error) {
	var config struct {
		Issuer string `json:"issuer"`
	}
	if err := readJSON(ctx, get, discovery, &config); err != nil {
		return Keys{}, err
	}
	var set struct {
		Keys []jwk `json:"keys"`
	}
	if err := readJSON(ctx, get, "/openid/v1/jwks", &set); err != nil {
		return Keys{}, err
	}
	if len(set.Keys) == 0 {
		return Keys{}, errors.New("the cluster has no key for its service accounts")
	}
	k := Keys{Issuer: config.Issuer}
	for _, j := range set.Keys {
		key, err := j.public()
		if err != nil {
			return Keys{}, fmt.Errorf("read the cluster's keys: %w", err)
		}
		der, err := x509.MarshalPKIXPublicKey(key)
		if err != nil {
			return Keys{}, fmt.Errorf("read the cluster's keys: %w", err)
		}
		k.PEM = append(k.PEM, string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})))
	}
	k.Published = published(ctx, k.Issuer)
	return k, nil
}

func readJSON(ctx context.Context, get func(context.Context, string) ([]byte, error), path string, out any) error {
	data, err := get(ctx, path)
	if err == nil {
		err = json.Unmarshal(data, out)
	}
	if err != nil {
		return fmt.Errorf("read the cluster's %s: %w", path, err)
	}
	return nil
}

type jwk struct {
	Kty, Crv, N, E, X, Y string
}

func (j jwk) public() (crypto.PublicKey, error) {
	number := func(s string) []byte {
		b, _ := base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
		return b
	}
	switch j.Kty {
	case "RSA":
		n, e := number(j.N), new(big.Int).SetBytes(number(j.E))
		if len(n) == 0 || !e.IsInt64() || e.Int64() < 3 || e.Int64() > 1<<31-1 {
			return nil, errors.New("an RSA key is malformed")
		}
		return &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(e.Int64())}, nil
	case "EC":
		curve, ok := map[string]elliptic.Curve{"P-256": elliptic.P256(), "P-384": elliptic.P384(), "P-521": elliptic.P521()}[j.Crv]
		if !ok {
			return nil, fmt.Errorf("an EC key uses the curve %q, which Vault does not take", j.Crv)
		}
		size := (curve.Params().BitSize + 7) / 8
		x, y := number(j.X), number(j.Y)
		if len(x) > size || len(y) > size {
			return nil, errors.New("an EC key is malformed")
		}
		point := make([]byte, 1+2*size)
		point[0] = 4 // uncompressed
		copy(point[1+size-len(x):], x)
		copy(point[1+2*size-len(y):], y)
		key, err := ecdsa.ParseUncompressedPublicKey(curve, point)
		if err != nil {
			return nil, fmt.Errorf("an EC key is malformed: %w", err)
		}
		return key, nil
	}
	return nil, fmt.Errorf("a key is of type %q: only RSA and EC are known", j.Kty)
}

// Published reports whether an issuer serves its discovery document over HTTPS
// to anyone, with a certificate anyone trusts.
func Published(ctx context.Context, issuer string) bool {
	u, err := url.Parse(issuer)
	if err != nil || u.Scheme != "https" || issuer == defaultIssuer {
		return false
	}
	ctx, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(issuer, "/")+discovery, nil)
	if err != nil {
		return false
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var said struct {
		Issuer string `json:"issuer"`
	}
	return resp.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&said) == nil && said.Issuer == issuer
}
