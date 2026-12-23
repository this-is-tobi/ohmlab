package agents

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	authv1 "k8s.io/api/authentication/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"

	"github.com/this-is-tobi/ohmlab/cli/internal/bootstrap"
	"github.com/this-is-tobi/ohmlab/cli/internal/runner"
	"github.com/this-is-tobi/ohmlab/cli/internal/ui"
	"github.com/this-is-tobi/ohmlab/cli/internal/vault"
)

const (
	// firstCertificate is how long the certificate placed here lasts: enough
	// for VSO to arrive through the agent, which then renews it.
	firstCertificate = 24 * time.Hour
	principalName    = "argocd-agent-principal"
	// helmGrace is how long an interrupted helm has to record it.
	helmGrace = 30 * time.Second
)

// End is one of the two clusters.
type End struct {
	Kube            kubernetes.Interface
	Dynamic         dynamic.Interface
	Context, Server string
}

// Add makes a cluster one the hub deploys to through an agent.
type Add struct {
	Cluster     string
	Hub, Remote End
	Repository  Repository
	// ChartDir is a chart to install in place of the instance's, Product a
	// checkout of the product.
	ChartDir, Product string
	// Values is the agent's values file, when the repository does not have it.
	Values string
	Helm   bootstrap.Kube // the remote
	Runner runner.Runner
	UI     *ui.UI
	// Vault opens the hub's Vault, with no login yet.
	Vault func(ctx context.Context) (*vault.Client, func(), error)
	Keys  func(ctx context.Context) (Keys, error)
	// Timeout is for each of the waits: the hub, Vault, then what the hub sends.
	Timeout time.Duration
	DryRun  bool
	Now     func() time.Time
}

// Run adds the cluster, or repairs it: what is already right stays.
func (a Add) Run(ctx context.Context) error {
	remote := Remote{Kube: a.Remote.Kube, Dynamic: a.Remote.Dynamic, Namespace: a.Repository.Namespace}
	if err := a.checkClusters(ctx, remote); err != nil {
		return err
	}
	keys, err := a.Keys(ctx)
	if err != nil {
		return err
	}
	missing, err := a.Repository.Missing(keys)
	if err != nil {
		return err
	}
	if len(missing) > 0 {
		a.UI.Info("The instances repository lacks what follows:")
		for _, m := range missing {
			a.UI.Info("\n# %s\n%s", m.File, strings.TrimSpace(m.YAML))
		}
		a.UI.Info("")
		return errors.New("commit what is above, let the hub sync it, then run this again")
	}
	chart, err := a.Repository.Chart(a.Product, a.ChartDir)
	if err != nil {
		return err
	}
	if a.Values == "" {
		a.Values = a.Repository.Values
	}
	if a.Values == "" {
		return fmt.Errorf("the instance %s keeps its values in a repository of its own: name its %s.yaml there with --values", a.Repository.Instance.Name, agentApp)
	}
	s, err := a.settings(ctx, chart)
	if err != nil {
		return err
	}

	a.UI.Info("Cluster %s: context %s, server %s", a.Cluster, a.Remote.Context, a.Remote.Server)
	a.UI.Info("Hub: context %s, server %s, principal %s", a.Hub.Context, a.Hub.Server, s.Principal)
	why := a.works(ctx, remote)
	if a.DryRun {
		return a.plan(ctx, chart, s, why)
	}
	step := a.UI.Step("Check the hub")
	if err := step.Done(a.wait(ctx, func(ctx context.Context) (string, error) { return a.hubLacks(ctx, s) })); err != nil {
		return err
	}
	if why == nil {
		a.UI.Info("The agent is connected: its certificate and its installation stay.")
	} else {
		a.UI.Info("Installs the agent, as %s in %s: %v", a.Repository.Release(), a.Repository.Namespace, why)
		ok, err := a.UI.Confirm(fmt.Sprintf("Add %s, on context %s (%s)? The hub then decides what runs there", a.Cluster, a.Remote.Context, a.Remote.Server))
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("not confirmed: nothing changed")
		}
		if err := a.install(ctx, remote, chart, s); err != nil {
			return err
		}
	}
	step = a.UI.Step("Wait for what the hub sends")
	if err := step.Done(a.arrive(ctx, remote)); err != nil {
		return err
	}
	a.UI.Info("%s goes through its agent, whose certificate renews itself.", a.Cluster)
	a.oldAccess(ctx)
	return nil
}

// works returns nil when the agent talks to the hub, else why not. Its probe
// takes half a minute to see that the hub refuses it, which the hub's own list
// tells at once.
func (a Add) works(ctx context.Context, remote Remote) error {
	if err := remote.Connected(ctx); err != nil {
		return err
	}
	cert, err := remote.Certificate(ctx)
	if err != nil || cert == nil {
		return err
	}
	blocked, err := Blocked(ctx, a.Hub.Kube, a.Repository.Namespace, cert)
	if err == nil && blocked {
		err = errors.New("the hub refuses its certificate")
	}
	return err
}

// checkClusters refuses a context that is not the cluster's.
func (a Add) checkClusters(ctx context.Context, remote Remote) error {
	uid := func(e End) (string, error) {
		n, err := e.Kube.CoreV1().Namespaces().Get(ctx, metav1.NamespaceSystem, metav1.GetOptions{})
		if err != nil {
			return "", fmt.Errorf("reach the cluster of context %s: %w", e.Context, err)
		}
		return string(n.UID), nil
	}
	hub, err := uid(a.Hub)
	if err != nil {
		return err
	}
	there, err := uid(a.Remote)
	if err != nil {
		return err
	}
	if hub == there {
		return fmt.Errorf("contexts %s and %s are the same cluster: the hub deploys to itself without an agent", a.Hub.Context, a.Remote.Context)
	}
	name, err := remote.Cluster(ctx)
	if err != nil {
		return err
	}
	if name != "" && name != a.Cluster {
		return fmt.Errorf("the cluster of context %s is %s: its agent has that name", a.Remote.Context, name)
	}
	return nil
}

// settings renders the chart with the instance's values. The render is read,
// never printed.
func (a Add) settings(ctx context.Context, chart bootstrap.Chart) (Settings, error) {
	if err := bootstrap.CheckHelm(ctx, a.Runner); err != nil {
		return Settings{}, err
	}
	if chart.Local() {
		if err := a.Runner.Run(ctx, runner.Cmd{Name: "helm", Args: []string{"dependency", "update", chart.Ref}, Grace: helmGrace}); err != nil {
			return Settings{}, err
		}
	}
	var out bytes.Buffer
	if err := a.Runner.Run(ctx, runner.Cmd{Name: "helm", Args: a.chartArgs(chart, "template"), Stdout: &out}); err != nil {
		return Settings{}, err
	}
	s, err := ReadSettings(out.Bytes())
	if err != nil {
		return Settings{}, err
	}
	if s.Cluster != a.Cluster {
		return Settings{}, fmt.Errorf("%s: agent.cluster is %q, and this adds %s", a.Values, s.Cluster, a.Cluster)
	}
	return s, nil
}

func (a Add) chartArgs(chart bootstrap.Chart, command ...string) []string {
	args := append(command, a.Repository.Release(), chart.Ref)
	if !chart.Local() {
		args = append(args, "--version", chart.Version)
	}
	return append(args, "--namespace", a.Repository.Namespace, "--values", a.Values)
}

// upgrade is the installation. What needs VSO comes with the Application,
// after VSO: until then the API server does not know those objects. Forcing
// takes back the fields that Application has applied since.
func (a Add) upgrade(chart bootstrap.Chart) runner.Cmd {
	args := append(a.chartArgs(chart, "upgrade", "--install"), "--create-namespace", "--set", "certificates.enabled=false", "--force-conflicts", "--wait", "--timeout", "10m")
	return runner.Cmd{Name: "helm", Args: append(args, a.Helm.Args()...), Grace: helmGrace}
}

func (a Add) plan(ctx context.Context, chart bootstrap.Chart, s Settings, why error) error {
	lacks, err := a.hubLacks(ctx, s)
	if err != nil {
		return err
	}
	if lacks != "" {
		a.UI.Warn("not yet: %s", lacks)
	}
	if why == nil {
		a.UI.Info("The agent is connected: nothing to install.")
		return nil
	}
	a.UI.Info("Would install the agent (%v):", why)
	a.UI.Info("Would check from there that %s and %s answer", s.Principal, s.Vault)
	a.UI.Info("Would log in to the hub's Vault as %s of that cluster, and place a certificate of %s in %s/%s", s.ServiceAccount, firstCertificate, a.Repository.Namespace, ClientSecret)
	a.UI.Info("Would run: %s", a.upgrade(chart))
	return nil
}

// wait looks until nothing is missing. An error ends it at once.
func (a Add) wait(ctx context.Context, look func(ctx context.Context) (missing string, err error)) error {
	limit, stop := context.WithTimeout(ctx, a.Timeout)
	defer stop()
	last := ""
	for {
		missing, err := look(limit)
		if err != nil || missing == "" {
			return err
		}
		// What a look says once the time is over is that the time is over.
		if missing != last && (limit.Err() == nil || last == "") {
			last = missing
			a.UI.Info("  not yet: %s", missing)
		}
		select {
		case <-limit.Done():
			if err := ctx.Err(); err != nil {
				return err
			}
			return fmt.Errorf("still not after %s: %s", a.Timeout, last)
		case <-time.After(poll):
		}
	}
}

// hubLacks says what the hub misses before an agent can call it.
func (a Add) hubLacks(ctx context.Context, s Settings) (string, error) {
	name := "cluster-" + a.Cluster
	o, err := a.Hub.Dynamic.Resource(pkiSecrets).Namespace(a.Repository.Namespace).Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return fmt.Sprintf("the hub has no VaultPKISecret %s: its Application %s has to sync clusters.%s", name, hubApp, a.Cluster), nil
	}
	if err != nil {
		return fmt.Sprintf("read the VaultPKISecret %s: %v", name, err), nil
	}
	d, err := a.Hub.Kube.AppsV1().Deployments(a.Repository.Namespace).Get(ctx, principalName, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return "the hub runs no principal: its Application " + hubApp + " has to sync agentPrincipal", nil
	}
	if err != nil {
		return fmt.Sprintf("read the hub's principal: %v", err), nil
	}
	if c := d.Spec.Template.Spec.Containers; len(c) > 0 && imageTag(c[0].Image) != imageTag(s.AgentImage) {
		return "", fmt.Errorf("the hub's principal is %s and the agent would be %s: it refuses any other version than its own (agentPrincipal.image.tag on the hub, agent.image.tag here)", imageTag(c[0].Image), imageTag(s.AgentImage))
	}
	if st := statusOf(o); !st.valid {
		return fmt.Sprintf("the hub's Vault gives no certificate for %s: %s", a.Cluster, st.why), nil
	}
	if d.Status.AvailableReplicas == 0 {
		return "the hub's principal is not ready", nil
	}
	return "", nil
}

func (a Add) install(ctx context.Context, remote Remote, chart bootstrap.Chart, s Settings) error {
	step := a.UI.Step("Check that the cluster reaches the hub")
	if err := step.Done(a.reach(ctx, remote, s)); err != nil {
		return err
	}
	step = a.UI.Step("Get the first certificate from the hub's Vault")
	if err := step.Done(a.certificate(ctx, remote, s)); err != nil {
		return err
	}
	step = a.UI.Step("Install the agent")
	return step.Done(a.Runner.Run(ctx, a.upgrade(chart)))
}

func (a Add) reach(ctx context.Context, remote Remote, s Settings) error {
	vaultAddress, err := hostPort(s.Vault)
	if err != nil {
		return fmt.Errorf("hubVault.address: %w", err)
	}
	_, err = a.Remote.Kube.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: remote.Namespace}}, metav1.CreateOptions{})
	if err != nil && !apierrors.IsAlreadyExists(err) {
		return fmt.Errorf("create the namespace %s: %w", remote.Namespace, err)
	}
	installed, err := remote.Cluster(ctx)
	if err != nil {
		return err
	}
	err = remote.Reach(ctx, s.ArgoCDImage, s.Principal, vaultAddress)
	// The policies an installed agent comes with may stop this pod alone.
	if err != nil && ctx.Err() == nil && (installed != "" || errors.Is(err, errCheck)) {
		a.UI.Warn("%v", err)
		return nil
	}
	return err
}

// certificate places a first certificate, obtained with the cluster's own
// login: it proves what VSO needs there, and only the cluster Git names can.
func (a Add) certificate(ctx context.Context, remote Remote, s Settings) error {
	accounts := a.Remote.Kube.CoreV1().ServiceAccounts(remote.Namespace)
	automount := false
	_, err := accounts.Create(ctx, &corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Name: s.ServiceAccount, Namespace: remote.Namespace}, AutomountServiceAccountToken: &automount}, metav1.CreateOptions{})
	if err != nil && !apierrors.IsAlreadyExists(err) {
		return fmt.Errorf("create the service account %s: %w", s.ServiceAccount, err)
	}
	var issued vault.Issued
	err = a.wait(ctx, func(ctx context.Context) (string, error) {
		seconds := int64(600)
		token, err := accounts.CreateToken(ctx, s.ServiceAccount, &authv1.TokenRequest{Spec: authv1.TokenRequestSpec{Audiences: []string{s.Audience}, ExpirationSeconds: &seconds}}, metav1.CreateOptions{})
		if err != nil {
			return fmt.Sprintf("a token of %s: %v", s.ServiceAccount, err), nil
		}
		client, stop, err := a.Vault(ctx)
		if err != nil {
			return fmt.Sprintf("the hub's Vault: %v", err), nil
		}
		defer stop()
		client.UseJWTLogin(s.AuthMount, s.AuthRole, token.Status.Token)
		issued, err = client.IssueCertificate(ctx, s.Mount, a.Cluster, a.Cluster, firstCertificate)
		switch {
		case err == nil:
			return "", nil
		case onItsWay(err):
			return fmt.Sprintf("the hub's Vault does not know the cluster (its configuration follows the Application %s): %v", vaultApp, err), nil
		case strings.Contains(err.Error(), "status 400"):
			return "", fmt.Errorf("the hub's Vault refuses this cluster (if its publicKeys have just changed in Git, let the hub sync, then run this again): %w", err)
		}
		return fmt.Sprintf("the hub's Vault: %v", err), nil
	})
	if err != nil {
		return err
	}
	return a.place(ctx, remote, issued)
}

// onItsWay reports the answers of a Vault that has not been given the
// cluster's login, role and policy yet.
func onItsWay(err error) bool {
	if errors.Is(err, vault.ErrForbidden) {
		return true
	}
	for _, partial := range []string{"could not load configuration", "could not be found", "unknown role"} {
		if strings.Contains(err.Error(), partial) {
			return true
		}
	}
	return false
}

// place writes the agent's Secret, and restarts an agent that had one: it
// follows its certificate there but reads the CA once, at its start, and a pod
// the hub has just refused still looks ready.
func (a Add) place(ctx context.Context, remote Remote, c vault.Issued) error {
	secrets := a.Remote.Kube.CoreV1().Secrets(remote.Namespace)
	data := map[string][]byte{corev1.TLSCertKey: []byte(c.Certificate), corev1.TLSPrivateKeyKey: []byte(c.PrivateKey), corev1.ServiceAccountRootCAKey: []byte(c.IssuingCA)}
	old, err := secrets.Get(ctx, ClientSecret, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		_, err = secrets.Create(ctx, &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: ClientSecret, Namespace: remote.Namespace}, Type: corev1.SecretTypeTLS, Data: data}, metav1.CreateOptions{})
		if err != nil {
			return fmt.Errorf("write the Secret %s: %w", ClientSecret, err)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("read the Secret %s: %w", ClientSecret, err)
	}
	if old.Data == nil {
		old.Data = map[string][]byte{}
	}
	for k, v := range data {
		old.Data[k] = v
	}
	if _, err := secrets.Update(ctx, old, metav1.UpdateOptions{}); err != nil {
		return fmt.Errorf("write the Secret %s: %w", ClientSecret, err)
	}
	return remote.restart(ctx)
}

// arrive waits for the agent, the Applications and VSO, which come in that
// order: a certificate VSO got proves the whole way.
func (a Add) arrive(ctx context.Context, remote Remote) error {
	asked := false
	return a.wait(ctx, func(ctx context.Context) (string, error) {
		if err := a.works(ctx, remote); err != nil {
			return err.Error(), nil
		}
		absent, says, err := a.applications(ctx, remote)
		if err != nil {
			return err.Error(), nil
		}
		if len(absent) > 0 {
			return "the cluster has not got the Applications " + strings.Join(absent, ", ") + says, nil
		}
		ours, why, err := remote.CertificateFromVSO(ctx)
		if err != nil {
			return err.Error(), nil
		}
		if ours {
			return "", nil
		}
		// VSO is content with the certificate it knows, and would look again
		// days after the one placed here has run out.
		if why == notTakenOver && !asked {
			if err := requestRenewal(ctx, a.Remote.Dynamic, remote.Namespace, ClientSecret, a.Now()); err != nil {
				return err.Error(), nil
			}
			asked = true
		}
		return why + says, nil
	})
}

// applications lists those the hub has for the cluster and the cluster has not,
// and what the hub says of those that fail.
func (a Add) applications(ctx context.Context, remote Remote) (absent []string, says string, err error) {
	hub, err := a.Hub.Dynamic.Resource(applications).Namespace(remote.Namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, "", fmt.Errorf("list the hub's Applications: %w", err)
	}
	there, err := a.Remote.Dynamic.Resource(applications).Namespace(remote.Namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, "", fmt.Errorf("list the cluster's Applications: %w", err)
	}
	have := map[string]bool{}
	for _, o := range there.Items {
		have[o.GetName()] = true
	}
	for i := range hub.Items {
		o := &hub.Items[i]
		if name, _, _ := unstructured.NestedString(o.Object, "spec", "destination", "name"); name != a.Cluster {
			continue
		}
		if !have[o.GetName()] {
			absent = append(absent, o.GetName())
		}
		if text := trouble(o); text != "" {
			says += fmt.Sprintf("; the hub says of %s: %s", o.GetName(), text)
		}
	}
	return absent, says, nil
}

// trouble is why an Application does not sync, empty when nothing says so.
func trouble(o *unstructured.Unstructured) string {
	text := ""
	if phase, _, _ := unstructured.NestedString(o.Object, "status", "operationState", "phase"); phase == "Failed" || phase == "Error" {
		text, _, _ = unstructured.NestedString(o.Object, "status", "operationState", "message")
	}
	conditions, _, _ := unstructured.NestedSlice(o.Object, "status", "conditions")
	for _, c := range conditions {
		c, _ := c.(map[string]any)
		if message, _ := c["message"].(string); strings.HasSuffix(fmt.Sprint(c["type"]), "Error") {
			text = message
		}
	}
	if len(text) > 300 {
		text = text[:300] + "..."
	}
	return text
}

// oldAccess tells what the fixed token of a cluster that had one leaves there.
func (a Add) oldAccess(ctx context.Context) {
	const name = "argocd-manager"
	if _, err := a.Remote.Kube.CoreV1().ServiceAccounts(metav1.NamespaceSystem).Get(ctx, name, metav1.GetOptions{}); err != nil {
		return
	}
	kubectl := "kubectl --context " + a.Remote.Context
	a.UI.Info("The account of its fixed token is still there, cluster-admin. Once no instance names the cluster by its URL any more:")
	a.UI.Info("  %s delete clusterrolebinding %s && %s -n %s delete serviceaccount %s", kubectl, name, kubectl, metav1.NamespaceSystem, name)
}

func quantities(cpu, memory string) corev1.ResourceList {
	return corev1.ResourceList{corev1.ResourceCPU: resource.MustParse(cpu), corev1.ResourceMemory: resource.MustParse(memory)}
}
