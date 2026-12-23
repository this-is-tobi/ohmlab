package cluster

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/ohmlab/cli/internal/config"
)

func TestNamesACertificateCanCarry(t *testing.T) {
	for _, name := range []string{"prod", "eu-1", strings.Repeat("a", 55)} {
		if err := checkName(name); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	// The last two are roles of the agents' CA.
	for _, name := range []string{"", "Prod", "prod.eu", "-prod", "prod/../x", strings.Repeat("a", 56), "principal", "jwt"} {
		if err := checkName(name); err == nil {
			t.Errorf("%q is taken", name)
		}
	}
}

func TestAddNeedsTheClustersContext(t *testing.T) {
	kubeconfig := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(kubeconfig, []byte("apiVersion: v1\nkind: Config\ncurrent-context: hub\nclusters:\n- {name: c, cluster: {server: 'https://127.0.0.1:1'}}\ncontexts:\n- {name: hub, context: {cluster: c, user: u}}\nusers:\n- {name: u, user: {}}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for remote, want := range map[string]string{"": "--cluster-context", "nowhere": `no context "nowhere"`} {
		_, err := connect(options{kubeconfig: kubeconfig, clusterContext: remote}, config.Settings{ContextName: "hub"})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", remote, err, want)
		}
	}
	if _, err := connect(options{kubeconfig: kubeconfig, clusterContext: "hub"}, config.Settings{ContextName: "ohmlab"}); err == nil || !strings.Contains(err.Error(), "--context") {
		t.Errorf("no hub: got %v", err)
	}
	if ends, err := connect(options{kubeconfig: kubeconfig, clusterContext: "hub"}, config.Settings{ContextName: "hub"}); err != nil || ends.remote.Context != "hub" || ends.hub.Server != "https://127.0.0.1:1" {
		t.Errorf("got %+v and %v", ends, err)
	}
}
