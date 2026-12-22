package breakglass

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"k8s.io/client-go/rest"
)

// errReplaced is a k3s token no server takes any more.
var errReplaced = errors.New("the servers refuse it, so it was replaced since: fetch the one in use with " +
	"ohmlab provision --tags k3s-masters, or end the rotation under way with ohmlab rotate k3s-token")

// TokenInUse returns a check of a k3s token: does the server behind cfg take
// it? One that cannot tell warns and lets the token through.
func TokenInUse(cfg *rest.Config, warn func(string)) func(ctx context.Context, token string) error {
	return func(ctx context.Context, token string) error {
		taken, err := takes(ctx, cfg, token)
		if err != nil {
			warn(fmt.Sprintf("nothing says whether the k3s token is the one in use: %v", err))
			return nil
		}
		if !taken {
			return errReplaced
		}
		return nil
	}
}

func takes(ctx context.Context, cfg *rest.Config, token string) (bool, error) {
	hash, credentials, _ := strings.Cut(strings.TrimPrefix(token, "K10"), "::")
	user, password, ok := strings.Cut(credentials, ":")
	if !ok || !strings.HasPrefix(token, "K10") {
		return false, errors.New("it does not name its cluster")
	}
	if cfg.Insecure {
		return false, errors.New("the kubeconfig does not check who the server is")
	}
	// The kubeconfig's own credentials would answer for the token.
	anonymous := rest.AnonymousClientConfig(cfg)
	anonymous.Timeout = 15 * time.Second
	client, err := rest.HTTPClientFor(anonymous)
	if err != nil {
		return false, err
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	get := func(path string, credentials *url.Userinfo) (int, []byte, error) {
		at, err := url.JoinPath(cfg.Host, path)
		if err != nil {
			return 0, nil, err
		}
		r, err := http.NewRequestWithContext(ctx, http.MethodGet, at, nil)
		if err != nil {
			return 0, nil, err
		}
		if credentials != nil {
			password, _ := credentials.Password()
			r.SetBasicAuth(credentials.Username(), password)
		}
		answer, err := client.Do(r)
		if err != nil {
			return 0, nil, err
		}
		defer answer.Body.Close()
		body, err := io.ReadAll(io.LimitReader(answer.Body, 1<<20))
		return answer.StatusCode, body, err
	}

	// The kubeconfig may point to a proxy, which must not get the password: only
	// k3s publishes, there, the CA the token names.
	_, ca, err := get("/cacerts", nil)
	if err != nil {
		return false, err
	}
	if !namesCA(hash, ca) {
		return false, errors.New("the kubeconfig does not lead straight to one of its k3s servers")
	}
	// k3s refuses a token it does not take (401) before it looks at what the
	// token may read (403).
	status, _, err := get("/v1-k3s/readyz", url.UserPassword(user, password))
	switch {
	case err != nil:
		return false, err
	case status == http.StatusUnauthorized:
		return false, nil
	case status == http.StatusOK || status == http.StatusForbidden:
		return true, nil
	}
	return false, fmt.Errorf("the server answers %d", status)
}
