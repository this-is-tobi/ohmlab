package vault

// The calls on the PKI engine that signs the Argo CD agents' certificates, and
// on the logins and policies of their clusters. No error carries a key.

import (
	"context"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Issued is a new certificate with its key, in PEM.
type Issued struct{ Certificate, PrivateKey, IssuingCA string }

// UseJWTLogin makes the client log in with a token another party signed, such
// as a remote cluster's service account token.
func (c *Client) UseJWTLogin(mount, role, jwt string) {
	c.UseLogin(func(ctx context.Context) (string, time.Duration, error) {
		return c.login(ctx, mount, map[string]string{"role": role, "jwt": jwt})
	})
}

// IssueCertificate asks a role of the engine for a certificate and its key.
func (c *Client) IssueCertificate(ctx context.Context, mount, role, commonName string, ttl time.Duration) (Issued, error) {
	var out struct {
		Certificate string `json:"certificate"`
		PrivateKey  string `json:"private_key"`
		IssuingCA   string `json:"issuing_ca"`
	}
	in := map[string]any{"common_name": commonName, "ttl": ttl.String()}
	if _, err := c.operate(ctx, "issue a certificate for "+commonName, http.MethodPost, fmt.Sprintf("/v1/%s/issue/%s", mount, role), in, &out); err != nil {
		return Issued{}, err
	}
	if out.Certificate == "" || out.PrivateKey == "" || out.IssuingCA == "" {
		return Issued{}, fmt.Errorf("issue a certificate for %s: Vault's answer lacks a part of it", commonName)
	}
	return Issued{Certificate: out.Certificate, PrivateKey: out.PrivateKey, IssuingCA: out.IssuingCA}, nil
}

// IssuedCertificates returns every certificate the engine keeps, its CA
// included. It is empty when there is no such engine.
func (c *Client) IssuedCertificates(ctx context.Context, mount string) ([]*x509.Certificate, error) {
	const op = "list the certificates issued"
	var list struct {
		Keys []string `json:"keys"`
	}
	status, err := c.operate(ctx, op, http.MethodGet, "/v1/"+mount+"/certs?list=true", nil, &list)
	if status == http.StatusNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var all []*x509.Certificate
	for _, serial := range list.Keys {
		var out struct {
			Certificate string `json:"certificate"`
		}
		status, err := c.operate(ctx, "read certificate "+serial, http.MethodGet, "/v1/"+mount+"/cert/"+serial, nil, &out)
		if status == http.StatusNotFound {
			continue // tidied since the list
		}
		if err != nil {
			return nil, err
		}
		cert, err := ParseCertificate([]byte(out.Certificate))
		if err != nil {
			return nil, fmt.Errorf("read certificate %s: %w", serial, err)
		}
		all = append(all, cert)
	}
	return all, nil
}

// ParseCertificate reads the first certificate of a PEM text.
func ParseCertificate(text []byte) (*x509.Certificate, error) {
	block, _ := pem.Decode(text)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, errors.New("not a PEM certificate")
	}
	return x509.ParseCertificate(block.Bytes)
}

// SerialNumber is a certificate's serial number as Vault writes it.
func SerialNumber(cert *x509.Certificate) string {
	var parts []string
	for _, b := range cert.SerialNumber.Bytes() {
		parts = append(parts, hex.EncodeToString([]byte{b}))
	}
	return strings.Join(parts, ":")
}

// Auths lists where auth methods are mounted, by name.
func (c *Client) Auths(ctx context.Context) ([]string, error) {
	mounts := map[string]any{}
	if _, err := c.operate(ctx, "list the logins", http.MethodGet, "/v1/sys/auth", nil, &mounts); err != nil {
		return nil, err
	}
	var out []string
	for path := range mounts {
		if name, ok := strings.CutSuffix(path, "/"); ok {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out, nil
}

// HasPKIRole reports whether the engine has that role.
func (c *Client) HasPKIRole(ctx context.Context, mount, role string) (bool, error) {
	status, err := c.operate(ctx, "read the role "+role, http.MethodGet, fmt.Sprintf("/v1/%s/roles/%s", mount, role), nil, nil)
	if status == http.StatusNotFound {
		return false, nil
	}
	return err == nil, err
}

// DisableAuth removes a login, and every token it gave. Removing what is not
// there is no error, here and below.
func (c *Client) DisableAuth(ctx context.Context, mount string) error {
	return c.remove(ctx, "disable the login "+mount, "/v1/sys/auth/"+mount)
}

// DeletePKIRole removes a role: nothing can be issued through it any more.
func (c *Client) DeletePKIRole(ctx context.Context, mount, role string) error {
	return c.remove(ctx, "delete the role "+role, fmt.Sprintf("/v1/%s/roles/%s", mount, role))
}

// DeletePolicy removes a policy.
func (c *Client) DeletePolicy(ctx context.Context, name string) error {
	return c.remove(ctx, "delete the policy "+name, "/v1/sys/policies/acl/"+name)
}

func (c *Client) remove(ctx context.Context, op, path string) error {
	status, err := c.operate(ctx, op, http.MethodDelete, path, nil, nil)
	if status == http.StatusNotFound {
		return nil
	}
	return err
}
