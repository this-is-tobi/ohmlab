package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// repo is an instances repository: a path under argo-cd/instances, its text.
type repo map[string]string

func (r repo) write(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "argo-cd", "instances")
	for name, text := range r {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func (r repo) with(name, text string) repo {
	out := repo{}
	for k, v := range r {
		out[k] = v
	}
	out[name] = text
	return out
}

func indent(text, by string) string {
	return by + strings.ReplaceAll(strings.TrimSpace(text), "\n", "\n"+by) + "\n"
}

// complete is a hub and the instance `eu` on the cluster `prod`, with all that
// `cluster add` asks for. The names differ on purpose.
func complete(key string) repo {
	return repo{
		"hub/instance.yaml": "instance: {name: hub}\n",
		"hub/core.yaml":     "apps:\n- {app: ohmlab, enabled: \"true\", namespace: argocd-system}\n- {app: vault-operator, enabled: \"true\"}\n",
		"hub/values/core/ohmlab.yaml": "agentPrincipal: {enabled: true, host: agents.example.com}\n" +
			"clusters:\n  prod: {agent: true}\n  old: {server: https://old.example.com:6443}\n" +
			"projects:\n  eu: {enabled: true, inherit: core, name: eu-core, destinations: [{name: prod, namespace: '*'}]}\n",
		"hub/values/core/vault-operator.yaml": "vault:\n  externalConfig:\n    spokeClusters:\n    - name: prod\n      agent: true\n      publicKeys:\n      - |\n" + indent(key, "        "),
		"eu/instance.yaml":                    "instance: {name: eu}\ndestination: {name: prod}\nprojects: {core: eu-core, tenant: eu-core}\n",
		"eu/core.yaml":                        "apps:\n- {app: argocd-agent, enabled: \"true\", namespace: argocd-system}\n",
		"eu/values/core/argocd-agent.yaml":    "agent: {cluster: prod}\n",
		"_example/instance.yaml":              "destination: {name: prod}\n",
		"_example/core.yaml":                  "apps:\n- {app: argocd-agent, enabled: \"true\"}\n",
	}
}

func read(t *testing.T, r repo, cluster string) Repository {
	t.Helper()
	got, err := ReadRepository(r.write(t), "", cluster)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestACompleteRepositoryMissesNothing(t *testing.T) {
	key := pemKey(t, newKey(t))
	r := read(t, complete(key), "prod")
	if r.Hub.Name != "hub" || r.Instance.Name != "eu" || r.Namespace != "argocd-system" || r.Release() != "argocd-agent" {
		t.Errorf("got %+v", r)
	}
	if filepath.Base(r.Values) != "argocd-agent.yaml" {
		t.Errorf("values: got %q", r.Values)
	}
	blocks, err := r.Missing(Keys{Issuer: k3sIssuer, PEM: []string{pemKey(t, newKey(t)), key}})
	if err != nil || len(blocks) != 0 {
		t.Errorf("got %v and %v", blocks, err)
	}
}

func TestMissingPrintsWhatToCommit(t *testing.T) {
	key := pemKey(t, newKey(t))
	r := read(t, complete(key), "nonprod")
	blocks, err := r.Missing(Keys{Issuer: "https://10.0.0.1:6443", PEM: []string{key}})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, b := range blocks {
		var any map[string]any
		if err := yaml.Unmarshal([]byte(b.YAML), &any); err != nil {
			t.Errorf("%s does not parse: %v\n%s", b.File, err, b.YAML)
		}
		got[b.File] += b.YAML
	}
	for file, wants := range map[string][]string{
		"argo-cd/instances/hub/values/core/ohmlab.yaml":           {"nonprod:", "agent: true", "name: nonprod", "inherit: core"},
		"argo-cd/instances/hub/values/core/vault-operator.yaml":   {"- name: nonprod", "agent: true", "issuer: https://10.0.0.1:6443", "publicKeys:", "- |", "-----BEGIN PUBLIC KEY-----"},
		"argo-cd/instances/nonprod/instance.yaml":                 {"destination:", "name: nonprod"},
		"argo-cd/instances/nonprod/core.yaml":                     {"app: argocd-agent", `enabled: "true"`, "namespace: argocd-system", "app: vault-operator"},
		"argo-cd/instances/nonprod/values/core/argocd-agent.yaml": {"cluster: nonprod", "host: agents.example.com", "address:"},
		// Without them the app would install a Vault there.
		"argo-cd/instances/nonprod/values/core/vault-operator.yaml": {"vault:\n  enabled: false", "vault-operator:\n  enabled: false", "address:"},
	} {
		for _, want := range wants {
			if !strings.Contains(got[file], want) {
				t.Errorf("%s lacks %q:\n%s", file, want, got[file])
			}
		}
	}
	if len(got) != 6 {
		t.Errorf("got %d files, want 6", len(got))
	}
}

func TestMissingAsksOnlyForWhatIsNotThere(t *testing.T) {
	key := pemKey(t, newKey(t))
	all := complete(key)
	keys := Keys{Issuer: k3sIssuer, PEM: []string{key}}
	for name, tc := range map[string]struct {
		r     repo
		file  string
		wants string
	}{
		"the cluster still has a server": {all.with("hub/values/core/ohmlab.yaml", "agentPrincipal: {enabled: true, host: a}\nclusters: {prod: {server: https://x}}\n"), "hub/values/core/ohmlab.yaml", "agent: true"},
		"its login is for secrets only":  {all.with("hub/values/core/vault-operator.yaml", "vault: {externalConfig: {spokeClusters: [{name: prod, publicKeys: ["+yamlString(key)+"]}]}}\n"), "hub/values/core/vault-operator.yaml", "agent: true"},
		"the agent's app is off":         {all.with("eu/core.yaml", "apps:\n- {app: argocd-agent, enabled: \"false\"}\n"), "eu/core.yaml", "app: argocd-agent"},
		"the agent has no values":        {all.with("eu/core.yaml", "apps:\n- {app: argocd-agent, enabled: \"true\", namespace: argocd-system, valuesPath: argo-cd/instances/eu/other.yaml}\n"), "eu/other.yaml", "cluster: prod"},
	} {
		blocks, err := read(t, tc.r, "prod").Missing(keys)
		if err != nil || len(blocks) != 1 || blocks[0].File != "argo-cd/instances/"+tc.file || !strings.Contains(blocks[0].YAML, tc.wants) {
			t.Errorf("%s: got %+v and %v", name, blocks, err)
		}
	}
}

func yamlString(s string) string {
	b, _ := yaml.Marshal([]string{s})
	var n yaml.Node
	_ = yaml.Unmarshal(b, &n)
	return `"` + strings.ReplaceAll(n.Content[0].Content[0].Value, "\n", `\n`) + `"`
}

func TestAPublicIssuerIsNotPinned(t *testing.T) {
	const issuer = "https://oidc.example.com/id/nonprod"
	key := pemKey(t, newKey(t))
	blocks, err := read(t, complete(key), "nonprod").Missing(Keys{Issuer: issuer, Published: true, PEM: []string{key}})
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range blocks {
		if strings.HasSuffix(b.File, "hub/values/core/vault-operator.yaml") && (!strings.Contains(b.YAML, "oidcDiscoveryUrl: "+issuer) || strings.Contains(b.YAML, "publicKeys")) {
			t.Errorf("got\n%s", b.YAML)
		}
	}
}

// The context may be another cluster's, or the cluster was rebuilt: neither
// may take the name.
func TestTheClusterMustBeTheOneGitNames(t *testing.T) {
	key := pemKey(t, newKey(t))
	other := Keys{Issuer: k3sIssuer, PEM: []string{pemKey(t, newKey(t))}}
	if _, err := read(t, complete(key), "prod").Missing(other); err == nil || !strings.Contains(err.Error(), "none of the keys") {
		t.Errorf("other keys: got %v", err)
	}
	url := complete(key).with("hub/values/core/vault-operator.yaml", "vault: {externalConfig: {spokeClusters: [{name: prod, agent: true, oidcDiscoveryUrl: https://oidc.example.com/id/prod}]}}\n")
	if _, err := read(t, url, "prod").Missing(Keys{Issuer: "https://oidc.example.com/id/other", Published: true, PEM: other.PEM}); err == nil || !strings.Contains(err.Error(), "https://oidc.example.com/id/other") {
		t.Errorf("another issuer: got %v", err)
	}
}

func TestARepositoryThatCannotWork(t *testing.T) {
	key := pemKey(t, newKey(t))
	all := complete(key)
	for name, tc := range map[string]struct {
		r    repo
		want string
	}{
		"two agents": {all.with("us/instance.yaml", "destination: {name: prod}\n").with("us/core.yaml", "apps:\n- {app: argocd-agent, enabled: \"true\"}\n"), "eu and us"},
		"no hub":     {all.with("hub/core.yaml", "apps: []\n"), "--instance"},
		"two hubs":   {all.with("us/instance.yaml", "").with("us/core.yaml", "apps:\n- {app: ohmlab, enabled: \"true\"}\n"), "hub, us"},
	} {
		if _, err := ReadRepository(tc.r.write(t), "", "prod"); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", name, err, tc.want)
		}
	}
	for name, tc := range map[string]struct {
		r    repo
		want string
	}{
		"no principal":      {all.with("hub/values/core/ohmlab.yaml", "clusters: {prod: {agent: true}}\n"), "agentPrincipal"},
		"another namespace": {all.with("eu/core.yaml", "apps:\n- {app: argocd-agent, enabled: \"true\", namespace: agents}\n"), "argocd-system"},
		"another cluster":   {all.with("eu/values/core/argocd-agent.yaml", "agent: {cluster: production}\n"), "production"},
	} {
		if _, err := read(t, tc.r, "prod").Missing(Keys{Issuer: k3sIssuer, PEM: []string{key}}); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", name, err, tc.want)
		}
	}
}

func TestValuesInARepositoryOfTheirOwn(t *testing.T) {
	r := complete(pemKey(t, newKey(t))).with("eu/instance.yaml", "destination: {name: prod}\nvaluesRepoURL: https://git.example.com/eu.git\n")
	delete(r, "eu/values/core/argocd-agent.yaml")
	if got := read(t, r, "prod"); !got.ValuesElsewhere || got.Values != "" {
		t.Errorf("got %+v", got)
	}
}

func TestMentionsSaysWhatToDelete(t *testing.T) {
	got := strings.Join(read(t, complete(pemKey(t, newKey(t))), "prod").Mentions(), "\n")
	for _, want := range []string{"hub/values/core/ohmlab.yaml: clusters.prod", "projects.eu", "hub/values/core/vault-operator.yaml: ", "spokeClusters", "argo-cd/instances/eu"} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q:\n%s", want, got)
		}
	}
	if none := read(t, complete(pemKey(t, newKey(t))), "nonprod").Mentions(); len(none) != 0 {
		t.Errorf("got %v", none)
	}
}
