package agents

import (
	"bytes"
	"cmp"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/this-is-tobi/ohmlab/cli/internal/bootstrap"
	"github.com/this-is-tobi/ohmlab/cli/internal/instance"
)

const (
	hubApp   = "ohmlab"
	vaultApp = "vault-operator"
	agentApp = "argocd-agent"
)

// Snippet is what a file of the instances repository lacks.
type Snippet struct{ File, YAML string }

// Repository is what the instances repository says of one remote cluster.
type Repository struct {
	// Hub runs the Argo CD the agent calls. Instance runs the agent; its name
	// is empty while no instance does.
	Hub, Instance instance.Instance
	// Namespace is Argo CD's on the hub, and so the agent's: Applications keep
	// theirs.
	Namespace string
	// Values is the file of the agent's values, empty when there is none.
	Values string
	// ValuesElsewhere is an instance that keeps its values in a repository of
	// its own.
	ValuesElsewhere bool

	cluster    string
	root       string // the repository's
	agent      app
	catalogs   map[string]yaml.Node
	hub        hubValues
	spoke      *spoke
	spokes     []spoke
	users      []string // the instances that go to the cluster
	vaultFile  string
	valuesFile string // where Values is, or should be
	values     agentValues
}

// app is an entry of a core.yaml or a tenant.yaml.
type app struct {
	App            string      `yaml:"app"`
	Enabled        string      `yaml:"enabled"`
	Chart          string      `yaml:"chart"`
	ChartPath      string      `yaml:"chartPath"`
	Catalog        string      `yaml:"catalog"`
	TargetRevision string      `yaml:"targetRevision"`
	Namespace      string      `yaml:"namespace"`
	ReleaseName    string      `yaml:"releaseName"`
	ValuesPath     string      `yaml:"valuesPath"`
	Destination    destination `yaml:"destination"`

	tier string
}

func (a app) runs(chart string) bool {
	return a.Enabled == "true" && cmp.Or(a.Chart, a.App) == chart
}

type destination struct {
	Name      string `yaml:"name"`
	Server    string `yaml:"server"`
	Namespace string `yaml:"namespace"`
}

type instanceFile struct {
	Destination    destination          `yaml:"destination"`
	DefaultCatalog string               `yaml:"defaultCatalog"`
	Catalogs       map[string]yaml.Node `yaml:"catalogs"`
	ValuesRepoURL  string               `yaml:"valuesRepoURL"`
}

type hubValues struct {
	AgentPrincipal struct {
		Enabled bool   `yaml:"enabled"`
		Host    string `yaml:"host"`
	} `yaml:"agentPrincipal"`
	Clusters map[string]struct {
		Agent bool `yaml:"agent"`
	} `yaml:"clusters"`
	Projects map[string]struct {
		Destinations []destination `yaml:"destinations"`
	} `yaml:"projects"`
}

type spoke struct {
	Name             string   `yaml:"name"`
	Agent            bool     `yaml:"agent,omitempty"`
	Issuer           string   `yaml:"issuer,omitempty"`
	OIDCDiscoveryURL string   `yaml:"oidcDiscoveryUrl,omitempty"`
	PublicKeys       []string `yaml:"publicKeys,omitempty"`
	Instances        []struct {
		Name string `yaml:"name"`
	} `yaml:"instances,omitempty"`
}

type agentValues struct {
	Agent struct {
		Cluster string `yaml:"cluster"`
	} `yaml:"agent"`
}

// folder is an instance with what its files say.
type folder struct {
	instance.Instance
	file instanceFile
	apps []app
}

// goesTo reports whether the instance, or one of its apps, runs on cluster.
func (f folder) goesTo(cluster string) bool {
	return f.file.Destination.Name == cluster || slices.ContainsFunc(f.apps, func(a app) bool { return a.Destination.Name == cluster })
}

func (f folder) app(chart string) (app, bool) {
	i := slices.IndexFunc(f.apps, func(a app) bool { return a.runs(chart) })
	if i < 0 {
		return app{}, false
	}
	return f.apps[i], true
}

// ReadRepository reads what the instance folders say of a cluster. hub names
// the hub's instance; without it, it is the only one that runs the ohmlab app.
func ReadRepository(instancesDir, hub, cluster string) (Repository, error) {
	root, err := filepath.Abs(filepath.Join(instancesDir, "..", ".."))
	if err != nil {
		return Repository{}, err
	}
	r := Repository{cluster: cluster, root: root}
	folders, err := readFolders(instancesDir)
	if err != nil {
		return Repository{}, err
	}
	hubFolder, err := pickHub(folders, instancesDir, hub)
	if err != nil {
		return Repository{}, err
	}
	r.Hub = hubFolder.Instance

	entry, _ := hubFolder.app(hubApp)
	r.Namespace = cmp.Or(entry.Namespace, bootstrap.DefaultNamespace)
	if err := readYAML(r.valuesOf(hubFolder, entry, hubApp), &r.hub, true); err != nil {
		return Repository{}, err
	}
	entry, _ = hubFolder.app(vaultApp)
	r.vaultFile = r.valuesOf(hubFolder, entry, vaultApp)
	var vault struct {
		Vault struct {
			ExternalConfig struct {
				SpokeClusters []spoke `yaml:"spokeClusters"`
			} `yaml:"externalConfig"`
		} `yaml:"vault"`
	}
	if err := readYAML(r.vaultFile, &vault, true); err != nil {
		return Repository{}, err
	}
	r.spokes = vault.Vault.ExternalConfig.SpokeClusters
	for _, s := range r.spokes {
		if s.Name == cluster {
			r.spoke = &s
		}
	}

	var agents []string
	for _, f := range folders {
		if !f.goesTo(cluster) {
			continue
		}
		r.users = append(r.users, f.Name)
		a, ok := f.app(agentApp)
		if !ok || cmp.Or(a.Destination.Name, f.file.Destination.Name) != cluster {
			continue
		}
		agents = append(agents, f.Name)
		r.Instance, r.agent, r.catalogs = f.Instance, a, f.file.Catalogs
		r.agent.Catalog = cmp.Or(a.Catalog, f.file.DefaultCatalog)
		r.ValuesElsewhere = f.file.ValuesRepoURL != ""
		r.valuesFile = r.valuesOf(f, a, agentApp)
	}
	if len(agents) > 1 {
		return Repository{}, fmt.Errorf("%s run the app %s on %s: the hub knows one agent per cluster", strings.Join(agents, " and "), agentApp, cluster)
	}
	if r.valuesFile != "" {
		switch err := readYAML(r.valuesFile, &r.values, false); {
		case err == nil:
			r.Values = r.valuesFile
		case !errors.Is(err, fs.ErrNotExist):
			return Repository{}, err
		}
	}
	return r, nil
}

func readFolders(instancesDir string) ([]folder, error) {
	entries, err := os.ReadDir(instancesDir)
	if err != nil {
		return nil, fmt.Errorf("read the instances: %w", err)
	}
	var out []folder
	for _, e := range entries {
		f := folder{Instance: instance.Instance{Name: e.Name(), Dir: filepath.Join(instancesDir, e.Name())}}
		if !e.IsDir() || strings.HasPrefix(e.Name(), "_") {
			continue
		}
		if err := readYAML(filepath.Join(f.Dir, instance.File), &f.file, false); errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return nil, err
		}
		for _, tier := range []string{"core", "tenant"} {
			var list struct {
				Apps []app `yaml:"apps"`
			}
			if err := readYAML(filepath.Join(f.Dir, tier+".yaml"), &list, true); err != nil {
				return nil, err
			}
			for _, a := range list.Apps {
				a.tier = tier
				f.apps = append(f.apps, a)
			}
		}
		out = append(out, f)
	}
	return out, nil
}

func pickHub(folders []folder, instancesDir, name string) (folder, error) {
	if name != "" {
		picked, err := instance.Pick(instancesDir, name)
		if err != nil {
			return folder{}, err
		}
		return folders[slices.IndexFunc(folders, func(f folder) bool { return f.Name == picked.Name })], nil
	}
	var hubs []folder
	var names []string
	for _, f := range folders {
		if _, ok := f.app(hubApp); ok {
			hubs, names = append(hubs, f), append(names, f.Name)
		}
	}
	switch len(hubs) {
	case 1:
		return hubs[0], nil
	case 0:
		return folder{}, fmt.Errorf("no instance of %s runs the app %s: name the one whose Argo CD is the hub with --instance", instancesDir, hubApp)
	}
	return folder{}, fmt.Errorf("%s run the app %s: name the one whose Argo CD is the hub with --instance", strings.Join(names, ", "), hubApp)
}

// valuesOf is where the values of an instance's app are.
func (r Repository) valuesOf(f folder, a app, name string) string {
	if a.ValuesPath != "" {
		return filepath.Join(r.root, a.ValuesPath)
	}
	return filepath.Join(f.Dir, "values", cmp.Or(a.tier, "core"), cmp.Or(a.App, name)+".yaml")
}

func readYAML(path string, out any, optional bool) error {
	data, err := os.ReadFile(path)
	if optional && errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := yaml.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// Release is the Helm release of the agent's Application, which takes over what
// the CLI installs: its selectors carry that name.
func (r Repository) Release() string {
	return cmp.Or(r.agent.ReleaseName, r.agent.App, agentApp)
}

// Chart is what the CLI installs: the published chart the instance's entry
// pins, or the one of the product checkout. The Application then runs what Git
// says.
func (r Repository) Chart(product, dir string) (bootstrap.Chart, error) {
	a := r.agent
	e := bootstrap.Entry{Chart: cmp.Or(a.Chart, agentApp), ChartPath: a.ChartPath, TargetRevision: a.TargetRevision}
	if e.ChartPath == "" {
		e.ChartPath = filepath.Join("argo-cd", "apps", e.Chart)
	}
	if node, ok := r.catalogs[a.Catalog]; ok && node.Tag == "!!str" {
		e.Catalog = a.Catalog
	}
	return bootstrap.ResolveChart(e, r.Instance.Dir, product, dir)
}

// Missing lists what Git needs before the cluster can be added. It is an error
// when Git and the cluster do not agree on who the cluster is.
func (r Repository) Missing(keys Keys) ([]Snippet, error) {
	if !r.hub.AgentPrincipal.Enabled || r.hub.AgentPrincipal.Host == "" {
		return nil, fmt.Errorf("the hub %s takes no agent yet: set agentPrincipal in its %s values, and vault.externalConfig.agentPrincipal in its %s ones", r.Hub.Name, hubApp, vaultApp)
	}
	if err := r.sameKeys(keys); err != nil {
		return nil, err
	}
	var out []Snippet
	add := func(path string, content any) error {
		text, err := encode(content)
		out = append(out, Snippet{File: r.relative(path), YAML: text})
		return err
	}
	hubFile := filepath.Join(r.Hub.Dir, "values", "core", hubApp+".yaml")
	on := map[string]any{"agent": true}
	var errs []error
	switch declared := r.hub.Clusters[r.cluster].Agent; {
	case len(r.users) == 0:
		content := map[string]any{"projects": map[string]project{
			r.cluster + "-core":   newProject(r.cluster, "core"),
			r.cluster + "-tenant": newProject(r.cluster, "tenant"),
		}}
		if !declared {
			content["clusters"] = map[string]any{r.cluster: on}
		}
		errs = append(errs, add(hubFile, content))
	case !declared:
		errs = append(errs, add(hubFile, map[string]any{"clusters": map[string]any{r.cluster: on}}))
	}
	if r.spoke == nil || !r.spoke.Agent {
		s := spoke{Name: r.cluster, Agent: true}
		switch {
		case r.spoke != nil: // its keys are there
		case keys.Published:
			s.OIDCDiscoveryURL = keys.Issuer
		default:
			s.PublicKeys = keys.PEM
			if keys.Issuer != defaultIssuer {
				s.Issuer = keys.Issuer
			}
		}
		errs = append(errs, add(r.vaultFile, map[string]any{"vault": map[string]any{"externalConfig": map[string]any{"spokeClusters": []spoke{s}}}}))
	}

	dir, valuesFile := r.Instance.Dir, r.valuesFile
	entry := fmt.Sprintf("- app: %s\n  enabled: \"true\"\n  namespace: %s\n  syncWave: 11\n", agentApp, r.Namespace)
	switch {
	case len(r.users) == 0:
		dir = filepath.Join(r.root, "argo-cd", "instances", r.cluster)
		out = append(out,
			Snippet{File: r.relative(filepath.Join(dir, instance.File)), YAML: fmt.Sprintf("# With the rest of a new instance, from argo-cd/instances/_example.\n"+
				"destination:\n  name: %[1]s\nprojects:\n  core: %[1]s-core\n  tenant: %[1]s-tenant\nvault:\n  hub: %[2]s\n", r.cluster, r.Hub.Name)},
			Snippet{File: r.relative(filepath.Join(dir, "core.yaml")), YAML: "apps:\n- app: " + vaultApp + "\n  enabled: \"true\"\n  namespace: vault-operator-system\n  syncWave: 10\n" + entry},
			Snippet{File: r.relative(filepath.Join(dir, "values", "core", vaultApp+".yaml")), YAML: "# The Vault Secrets Operator alone, which renews the agent's certificate.\n" +
				"vault-operator:\n  enabled: false\nvault:\n  enabled: false\nvaultOidcCredentials:\n  enabled: false\nvso:\n  defaultVaultConnection:\n" +
				"    # The hub's Vault, as this cluster reaches it.\n    address: https://vault.example.com\n    caCertSecret: \"\"\n"})
	case r.Instance.Name == "":
		dir = filepath.Join(r.root, "argo-cd", "instances", r.users[0])
		out = append(out, Snippet{File: r.relative(filepath.Join(dir, "core.yaml")), YAML: "apps:\n" + entry})
	case cmp.Or(r.agent.Namespace, r.agent.App) != r.Namespace:
		return nil, fmt.Errorf("%s runs the app %s in the namespace %s: it has to be %s, where the hub's Argo CD runs", r.Instance.Name, agentApp, cmp.Or(r.agent.Namespace, r.agent.App), r.Namespace)
	}
	if valuesFile == "" {
		valuesFile = filepath.Join(dir, "values", "core", agentApp+".yaml")
		if _, err := os.Stat(valuesFile); err == nil {
			return out, errors.Join(errs...)
		}
	}
	switch {
	case r.Values == "" && !r.ValuesElsewhere:
		out = append(out, Snippet{File: r.relative(valuesFile), YAML: fmt.Sprintf("agent:\n  cluster: %s\n  principal:\n    host: %s\n"+
			"hubVault:\n  # The hub's Vault, as this cluster reaches it.\n  address: https://vault.example.com\n", r.cluster, r.hub.AgentPrincipal.Host)})
	case r.Values != "" && r.values.Agent.Cluster != r.cluster:
		return nil, fmt.Errorf("%s: agent.cluster is %q, and the instance goes to %s", r.relative(r.Values), r.values.Agent.Cluster, r.cluster)
	}
	return out, errors.Join(errs...)
}

// project is an AppProject for a cluster's instance, as the ohmlab chart takes it.
type project struct {
	Enabled      bool                `yaml:"enabled"`
	Inherit      string              `yaml:"inherit"`
	Name         string              `yaml:"name"`
	Destinations []map[string]string `yaml:"destinations"`
}

func newProject(cluster, tier string) project {
	return project{Enabled: true, Inherit: tier, Name: cluster + "-" + tier, Destinations: []map[string]string{{"name": cluster, "namespace": "*"}}}
}

// sameKeys refuses a cluster that is not the one Git names: another context, or
// a cluster built again.
func (r Repository) sameKeys(keys Keys) error {
	if r.spoke == nil {
		return nil
	}
	if url := r.spoke.OIDCDiscoveryURL; url != "" {
		if url != keys.Issuer {
			return fmt.Errorf("this cluster's issuer is %s, and %s names %s for %s: is it the right context?", keys.Issuer, r.relative(r.vaultFile), url, r.cluster)
		}
		return nil
	}
	for _, pinned := range r.spoke.PublicKeys {
		if slices.ContainsFunc(keys.PEM, func(k string) bool { return samePEM(k, pinned) }) {
			return nil
		}
	}
	return fmt.Errorf("this cluster signs with none of the keys %s has for %s. Is it the right context? If the cluster was built again, or changed its keys, replace publicKeys there with what follows, and let the hub sync before you run this again:\n%s",
		r.relative(r.vaultFile), r.cluster, strings.Join(keys.PEM, ""))
}

func samePEM(a, b string) bool {
	one, _ := pem.Decode([]byte(a))
	other, _ := pem.Decode([]byte(b))
	if one == nil || other == nil {
		return false
	}
	if _, err := x509.ParsePKIXPublicKey(other.Bytes); err != nil {
		return false
	}
	return bytes.Equal(one.Bytes, other.Bytes)
}

// instanceLogins sorts the logins Git gives to instances in the hub's Vault:
// this cluster's, and the others'. One that moves between two is in both.
// Those of a cluster listed without an agent stay: its instances still read
// their secrets, and only its agent left.
func (r Repository) instanceLogins() (own, stay, others []string) {
	for _, s := range r.spokes {
		for _, i := range s.Instances {
			switch login := instanceLogin + i.Name; {
			case s.Name != r.cluster:
				others = append(others, login)
			case s.Agent:
				own = append(own, login)
			default:
				stay = append(stay, login)
			}
		}
	}
	return own, stay, others
}

// Mentions lists what names the cluster in the repository.
func (r Repository) Mentions() []string {
	var out []string
	hubFile := r.relative(filepath.Join(r.Hub.Dir, "values", "core", hubApp+".yaml"))
	if r.hub.Clusters[r.cluster].Agent {
		out = append(out, fmt.Sprintf("%s: clusters.%s", hubFile, r.cluster))
	}
	for _, name := range slices.Sorted(maps.Keys(r.hub.Projects)) {
		if slices.ContainsFunc(r.hub.Projects[name].Destinations, func(d destination) bool { return d.Name == r.cluster }) {
			out = append(out, fmt.Sprintf("%s: projects.%s", hubFile, name))
		}
	}
	if r.spoke != nil && r.spoke.Agent {
		out = append(out, fmt.Sprintf("%s: its entry of vault.externalConfig.spokeClusters", r.relative(r.vaultFile)))
	}
	for _, name := range r.users {
		out = append(out, fmt.Sprintf("argo-cd/instances/%s: the instance, or its destination", name))
	}
	return out
}

func (r Repository) relative(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	if rel, err := filepath.Rel(r.root, path); err == nil && !strings.HasPrefix(rel, "..") {
		return filepath.ToSlash(rel)
	}
	return path
}

func encode(content any) (string, error) {
	var b bytes.Buffer
	e := yaml.NewEncoder(&b)
	e.SetIndent(2)
	err := errors.Join(e.Encode(content), e.Close())
	return b.String(), err
}
