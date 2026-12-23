package agents

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	authv1 "k8s.io/api/authentication/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/this-is-tobi/ohmlab/cli/internal/bootstrap"
	"github.com/this-is-tobi/ohmlab/cli/internal/runner"
	"github.com/this-is-tobi/ohmlab/cli/internal/runner/runnertest"
	"github.com/this-is-tobi/ohmlab/cli/internal/ui"
	"github.com/this-is-tobi/ohmlab/cli/internal/vault"
	"github.com/this-is-tobi/ohmlab/cli/internal/vault/vaulttest"
)

const remoteToken = "the remote's own token"

// world is a hub that declares prod, a remote cluster, and what happens on it
// once Helm has installed the agent.
type world struct {
	*vaulttest.Server
	t              *testing.T
	add            Add
	hub, remote    *fake.Clientset
	hubDyn, remDyn *dynamicfake.FakeDynamicClient
	helm           *runnertest.Fake
	out            bytes.Buffer
	unreachable    string // what the probe reports
	arrives        bool   // whether the hub's Applications reach the remote
}

func namespace(uid string) *corev1.Namespace {
	return &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "kube-system", UID: types.UID(uid)}}
}

func principal(tag string) *appsv1.Deployment {
	d := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: "argocd-agent-principal", Namespace: ns}, Status: appsv1.DeploymentStatus{AvailableReplicas: 1}}
	d.Spec.Template.Spec.Containers = []corev1.Container{{Image: "registry.example.com/argocd-agent:" + tag}}
	return d
}

func application(name, cluster string) *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: map[string]any{"apiVersion": "argoproj.io/v1alpha1", "kind": "Application",
		"metadata": map[string]any{"name": name, "namespace": ns}, "spec": map[string]any{"destination": map[string]any{"name": cluster}}}}
}

func newWorld(t *testing.T) *world {
	t.Helper()
	poll = time.Millisecond
	w := &world{Server: vaulttest.New(t, vaulttest.Options{}), t: t, arrives: true,
		hub: fake.NewClientset(namespace("hub"), principal("v0.11.1")), remote: fake.NewClientset(namespace("remote")),
		hubDyn: dynamicWith(synced(clusterSecret("prod"), "aa:01", true, ""), application("prod-app", "prod"), application("other-app", "other")),
		remDyn: dynamicWith()}
	w.AddAgentCluster(t, "prod")
	w.AcceptJWT("jwt-agent-prod", remoteToken)
	w.remote.PrependReactor("create", "serviceaccounts", func(a k8stesting.Action) (bool, runtime.Object, error) {
		if a.GetSubresource() != "token" {
			return false, nil, nil
		}
		return true, &authv1.TokenRequest{Status: authv1.TokenRequestStatus{Token: remoteToken}}, nil
	})
	w.remote.PrependReactor("create", "pods", func(a k8stesting.Action) (bool, runtime.Object, error) {
		p := a.(k8stesting.CreateAction).GetObject().(*corev1.Pod)
		p.Status.Phase = corev1.PodSucceeded
		if w.unreachable != "" {
			p.Status.Phase = corev1.PodFailed
		}
		p.Status.ContainerStatuses = []corev1.ContainerStatus{{State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Message: w.unreachable}}}}
		return false, nil, nil
	})
	w.helm = &runnertest.Fake{Handle: w.runHelm}
	key := pemKey(t, newKey(t))
	w.add = Add{
		Cluster: "prod", Repository: read(t, complete(key), "prod"), ChartDir: chartDir(t), Runner: w.helm, Timeout: 30 * time.Second, Now: time.Now,
		Hub:    End{Kube: w.hub, Dynamic: w.hubDyn, Context: "hub-ctx", Server: "https://hub:6443"},
		Remote: End{Kube: w.remote, Dynamic: w.remDyn, Context: "prod-ctx", Server: "https://prod:6443"},
		Helm:   bootstrap.Kube{Context: "prod-ctx"},
		Keys:   func(context.Context) (Keys, error) { return Keys{Issuer: k3sIssuer, PEM: []string{key}}, nil },
		Vault:  newWorldVault(w),
	}
	w.answer("y\n")
	return w
}

func newWorldVault(w *world) func(context.Context) (*vault.Client, func(), error) {
	return func(context.Context) (*vault.Client, func(), error) {
		c, err := vault.NewClient(vault.ClientConfig{Address: w.URL})
		return c, func() {}, err
	}
}

func chartDir(t *testing.T) string {
	t.Helper()
	dir := repo{"Chart.yaml": "name: argocd-agent\n"}.write(t)
	return dir
}

func (w *world) answer(typed string) {
	w.add.UI = ui.New(ui.Options{Out: &w.out, Err: &w.out, In: strings.NewReader(typed), Mode: ui.Human})
}

func (w *world) runHelm(c runner.Cmd) error {
	switch c.Args[0] {
	case "version":
		_, err := io.WriteString(c.Stdout, "v4.3.1")
		return err
	case "template":
		_, err := io.WriteString(c.Stdout, manifests)
		return err
	case "upgrade":
		w.agentRuns("prod")
		if w.arrives {
			w.vsoTakesOver()
		}
	}
	return nil
}

func (w *world) agentRuns(cluster string) {
	ctx := w.t.Context()
	_, _ = w.remote.AppsV1().Deployments(ns).Create(ctx, agentDeployment(cluster), metav1.CreateOptions{})
	_ = w.remote.Tracker().Add(agentPod(true, ""))
}

// vsoTakesOver is what comes from the hub: its Applications, then VSO, which
// replaces the agent's certificate.
func (w *world) vsoTakesOver() {
	w.t.Helper()
	ctx := w.t.Context()
	_, _ = w.remDyn.Resource(applications).Namespace(ns).Create(ctx, application("prod-app", "prod"), metav1.CreateOptions{})
	mine := w.IssueFor(w.t, "prod", 336*time.Hour)
	w.placeCertificate(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: mine.Raw}))
	_, err := w.remDyn.Resource(pkiSecrets).Namespace(ns).Create(ctx, synced(pkiSecret(ClientSecret, nil), vault.SerialNumber(mine), true, ""), metav1.CreateOptions{})
	if err != nil {
		w.t.Error(err)
	}
}

// vsoRenews makes VSO get this certificate the next time it is asked for one.
func (w *world) vsoRenews(cert *x509.Certificate) {
	w.remDyn.PrependReactor("patch", pkiSecrets.Resource, func(k8stesting.Action) (bool, runtime.Object, error) {
		w.placeCertificate(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw}))
		o := synced(pkiSecret(ClientSecret, nil), vault.SerialNumber(cert), true, "")
		return true, o, w.remDyn.Tracker().Update(pkiSecrets, o, ns)
	})
}

func (w *world) placeCertificate(crt []byte) {
	w.t.Helper()
	s := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: ClientSecret, Namespace: ns}, Type: corev1.SecretTypeTLS, Data: map[string][]byte{"tls.crt": crt, "tls.key": []byte("k"), "ca.crt": []byte("the old CA")}}
	secrets := w.remote.CoreV1().Secrets(ns)
	if _, err := secrets.Create(w.t.Context(), s, metav1.CreateOptions{}); err == nil {
		return
	}
	if _, err := secrets.Update(w.t.Context(), s, metav1.UpdateOptions{}); err != nil {
		w.t.Error(err)
	}
}

// ran lists the helm commands that change a cluster.
func (w *world) ran() []string {
	var out []string
	for _, c := range w.helm.Calls {
		if c.Args[0] != "version" && c.Args[0] != "template" && c.Args[0] != "dependency" {
			out = append(out, c.String())
		}
	}
	return out
}

func writes(actions []k8stesting.Action) []string {
	var out []string
	for _, a := range actions {
		if !slices.Contains([]string{"get", "list", "watch"}, a.GetVerb()) {
			out = append(out, strings.TrimSuffix(a.GetVerb()+" "+a.GetResource().Resource+"/"+a.GetSubresource(), "/"))
		}
	}
	return out
}

// untouched fails when anything was written on either cluster.
func (w *world) untouched(what string) {
	w.t.Helper()
	all := slices.Concat(writes(w.hub.Actions()), writes(w.hubDyn.Actions()), writes(w.remote.Actions()), writes(w.remDyn.Actions()), w.ran())
	if len(all) != 0 {
		w.t.Errorf("%s: it wrote %v", what, all)
	}
}

func TestAddInstallsTheAgentWithItsFirstCertificate(t *testing.T) {
	w := newWorld(t)
	w.arrives = false
	placed := make(chan *corev1.Secret, 1)
	w.helm.Handle = func(c runner.Cmd) error {
		if c.Args[0] == "upgrade" {
			s, err := w.remote.CoreV1().Secrets(ns).Get(t.Context(), ClientSecret, metav1.GetOptions{})
			if err != nil {
				t.Errorf("Helm ran before the certificate was there: %v", err)
			}
			placed <- s
			w.agentRuns("prod")
			w.vsoTakesOver()
			return nil
		}
		return w.runHelm(c)
	}
	if err := w.add.Run(t.Context()); err != nil {
		t.Fatalf("%v\n%s", err, &w.out)
	}
	s := <-placed
	cert, err := vault.ParseCertificate(s.Data["tls.crt"])
	if err != nil {
		t.Fatal(err)
	}
	if left := time.Until(cert.NotAfter); cert.Subject.CommonName != "prod" || left > 24*time.Hour || left < 23*time.Hour {
		t.Errorf("got a certificate for %s, for %s", cert.Subject.CommonName, left)
	}
	if s.Type != corev1.SecretTypeTLS || len(s.Data["tls.key"]) == 0 || len(s.Data["ca.crt"]) == 0 {
		t.Errorf("the Secret of type %s lacks a part", s.Type)
	}
	ran := w.ran()
	if len(ran) != 1 {
		t.Fatalf("helm ran %v", ran)
	}
	for _, want := range []string{"upgrade --install argocd-agent ", "--namespace argocd-system", "certificates.enabled=false", "--kube-context prod-ctx", "--force-conflicts", "values/core/argocd-agent.yaml"} {
		if !strings.Contains(ran[0], want) {
			t.Errorf("lacks %q: %s", want, ran[0])
		}
	}
	if got := slices.Concat(writes(w.hub.Actions()), writes(w.hubDyn.Actions())); len(got) != 0 {
		t.Errorf("it wrote on the hub: %v", got)
	}
	if out := w.out.String(); strings.Contains(out, "PRIVATE KEY") || strings.Contains(out, remoteToken) {
		t.Errorf("a secret is printed:\n%s", out)
	}
	pods, _ := w.remote.CoreV1().Pods(ns).List(t.Context(), metav1.ListOptions{})
	if len(pods.Items) != 1 {
		t.Errorf("%d pods are left, want the agent's alone", len(pods.Items))
	}
}

func TestAddPrintsWhatGitLacksAndStops(t *testing.T) {
	w := newWorld(t)
	w.add.Cluster = "nonprod"
	keys, _ := w.add.Keys(t.Context())
	w.add.Repository = read(t, complete(keys.PEM[0]), "nonprod")
	err := w.add.Run(t.Context())
	if err == nil || !strings.Contains(err.Error(), "run this again") {
		t.Errorf("got %v", err)
	}
	if out := w.out.String(); !strings.Contains(out, "argo-cd/instances/hub/values/core/ohmlab.yaml") || !strings.Contains(out, "BEGIN PUBLIC KEY") {
		t.Errorf("got\n%s", out)
	}
	w.untouched("Git lacks the cluster")
}

func TestAddAgainLeavesAnAgentThatWorks(t *testing.T) {
	w := newWorld(t)
	w.agentRuns("prod")
	w.vsoTakesOver()
	w.remote.ClearActions()
	w.remDyn.ClearActions()
	w.answer("") // nothing to ask for
	if err := w.add.Run(t.Context()); err != nil {
		t.Fatalf("%v\n%s", err, &w.out)
	}
	w.untouched("the agent works")
}

// The agent's probe takes half a minute to see that the hub refuses it, and
// until then the cluster looks fine.
func TestAddReplacesACertificateTheHubRefuses(t *testing.T) {
	w := newWorld(t)
	w.agentRuns("prod")
	w.vsoTakesOver()
	remote := Remote{Kube: w.remote, Dynamic: w.remDyn, Namespace: ns}
	refused, err := remote.Certificate(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := Block(t.Context(), w.hub, ns, "prod", []*x509.Certificate{refused}); err != nil {
		t.Fatal(err)
	}
	w.remote.ClearActions()
	restarted := false
	w.helm.Handle = func(c runner.Cmd) error {
		if c.Args[0] != "upgrade" {
			return w.runHelm(c)
		}
		restarted = slices.Contains(writes(w.remote.Actions()), "delete pods")
		_ = w.remote.Tracker().Add(agentPod(true, ""))
		// VSO still counts on the certificate it got, until it is asked again.
		w.vsoRenews(w.IssueFor(t, "prod", 336*time.Hour))
		return nil
	}
	if err := w.add.Run(t.Context()); err != nil {
		t.Fatalf("%v\n%s", err, &w.out)
	}
	if len(w.ran()) != 1 {
		t.Errorf("helm ran %v", w.ran())
	}
	if !restarted {
		t.Error("the agent's pod stays, which looks ready whatever the hub answers")
	}
	now, err := remote.Certificate(t.Context())
	if err != nil || Fingerprint(now) == Fingerprint(refused) {
		t.Errorf("the agent still has the certificate the hub refuses (%v)", err)
	}
	if out := w.out.String(); !strings.Contains(out, "the hub refuses its certificate") {
		t.Errorf("it does not say why:\n%s", out)
	}
}

func TestAddRefusesTheWrongCluster(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(w *world)
		want   string
	}{
		"the hub itself": {func(w *world) {
			w.remote = fake.NewClientset(namespace("hub"))
			w.add.Remote.Kube = w.remote
		}, "same cluster"},
		"another cluster's agent": {func(w *world) { w.agentRuns("eu") }, "eu"},
		"other keys": {func(w *world) {
			other := pemKey(t, newKey(t))
			w.add.Keys = func(context.Context) (Keys, error) { return Keys{Issuer: k3sIssuer, PEM: []string{other}}, nil }
		}, "none of the keys"},
		"values of another cluster": {func(w *world) {
			w.helm.Handle = func(c runner.Cmd) error {
				if c.Args[0] == "template" {
					_, err := io.WriteString(c.Stdout, strings.ReplaceAll(manifests, `"prod"`, `"eu"`))
					return err
				}
				return w.runHelm(c)
			}
		}, "eu"},
		"a hub of another version": {func(w *world) {
			w.hub = fake.NewClientset(namespace("hub"), principal("v0.10.1"))
			w.add.Hub.Kube = w.hub
		}, "v0.10.1"},
	} {
		w := newWorld(t)
		tc.change(w)
		w.remote.ClearActions()
		if err := w.add.Run(t.Context()); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", name, err, tc.want)
		}
		w.untouched(name)
	}
}

func TestAddSaysWhatTheHubLacks(t *testing.T) {
	down := principal("v0.11.1")
	down.Status.AvailableReplicas = 0
	for name, tc := range map[string]struct {
		objs []runtime.Object
		hub  []runtime.Object
		want string
	}{
		"not synced":       {nil, []runtime.Object{namespace("hub"), principal("v0.11.1")}, "cluster-prod"},
		"Vault is not":     {[]runtime.Object{synced(clusterSecret("prod"), "", false, "unknown role: prod")}, []runtime.Object{namespace("hub"), principal("v0.11.1")}, "unknown role: prod"},
		"no principal":     {[]runtime.Object{synced(clusterSecret("prod"), "aa:01", true, "")}, []runtime.Object{namespace("hub")}, "runs no principal"},
		"a principal down": {[]runtime.Object{synced(clusterSecret("prod"), "aa:01", true, "")}, []runtime.Object{namespace("hub"), down}, "is not ready"},
	} {
		w := newWorld(t)
		w.add.Timeout = 20 * time.Millisecond
		w.add.Hub.Dynamic, w.add.Hub.Kube = dynamicWith(tc.objs...), fake.NewClientset(tc.hub...)
		if err := w.add.Run(t.Context()); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", name, err, tc.want)
		}
		w.untouched(name)
	}
}

func TestAddWaitsForVaultToKnowTheCluster(t *testing.T) {
	w := newWorld(t)
	w.Server = vaulttest.New(t, vaulttest.Options{})
	w.add.Timeout = 5 * time.Second
	go func() {
		time.Sleep(20 * time.Millisecond)
		w.AddAgentCluster(t, "prod")
		w.AcceptJWT("jwt-agent-prod", remoteToken)
	}()
	if err := w.add.Run(t.Context()); err != nil {
		t.Fatalf("%v\n%s", err, &w.out)
	}
}

func TestAddFailsAtOnceWhenVaultRefusesTheKeys(t *testing.T) {
	w := newWorld(t)
	w.Server = vaulttest.New(t, vaulttest.Options{})
	w.AddAgentCluster(t, "prod") // and takes no token
	w.add.Timeout = time.Hour
	err := w.add.Run(t.Context())
	if err == nil || !strings.Contains(err.Error(), "no known key") {
		t.Errorf("got %v", err)
	}
	if strings.Contains(err.Error(), remoteToken) {
		t.Error("the token is in the error")
	}
	if ran := w.ran(); len(ran) != 0 {
		t.Errorf("helm ran %v", ran)
	}
}

func TestAddStopsWhenTheHubIsOutOfReach(t *testing.T) {
	w := newWorld(t)
	w.unreachable = "agents.example.com:443 does not answer\nvault.example.com:443 does not resolve\n"
	err := w.add.Run(t.Context())
	if err == nil || !strings.Contains(err.Error(), "agents.example.com:443 does not answer; vault.example.com:443 does not resolve") {
		t.Errorf("got %v", err)
	}
	if ran := w.ran(); len(ran) != 0 {
		t.Errorf("helm ran %v", ran)
	}
	if pods, _ := w.remote.CoreV1().Pods(ns).List(t.Context(), metav1.ListOptions{}); len(pods.Items) != 0 {
		t.Error("the check's pod is left")
	}
}

// The policies of an installed agent may stop the check's pod alone, and a
// cluster may refuse that pod: neither says that the hub is out of reach.
func TestAddGoesOnWhenTheCheckSaysNothing(t *testing.T) {
	again := newWorld(t)
	again.unreachable = "agents.example.com:443 does not answer"
	_ = again.remote.Tracker().Add(agentDeployment("prod"))
	refused := newWorld(t)
	refused.remote.PrependReactor("create", "pods", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("an admission webhook denied the request")
	})
	for want, w := range map[string]*world{"does not answer": again, "denied the request": refused} {
		if err := w.add.Run(t.Context()); err != nil {
			t.Errorf("%s: %v", want, err)
		}
		if out := w.out.String(); !strings.Contains(out, "warning: ") || !strings.Contains(out, want) {
			t.Errorf("it does not warn that %q:\n%s", want, out)
		}
	}
}

// Vault 2.2.3's own answers.
func TestWhatVaultSaysBeforeItsConfiguration(t *testing.T) {
	for want, errs := range map[bool][]error{
		true: {
			fmt.Errorf("login to m: %w: permission denied", vault.ErrForbidden), // no such login
			errors.New("login to m: status 400: could not load configuration"),
			errors.New(`login to m: status 400: role "argocd-agent" could not be found`),
			errors.New("issue a certificate for prod: status 400: unknown role: prod"),
		},
		false: {
			errors.New("login to m: status 400: error verifying token signature: no known key successfully validated the token signature"),
			errors.New("login to m: status 400: error validating claims: invalid subject (sub) claim"),
			errors.New("login to m: status 503: Vault is sealed"),
		},
	} {
		for _, err := range errs {
			if onItsWay(err) != want {
				t.Errorf("%v: want %v", err, want)
			}
		}
	}
}

// A Vault that does not answer is not one that lacks the cluster.
func TestAVaultOutOfReachIsNotBlamedOnItsConfiguration(t *testing.T) {
	w := newWorld(t)
	w.add.Timeout = 100 * time.Millisecond
	w.add.Vault = func(context.Context) (*vault.Client, func(), error) {
		return nil, nil, errors.New("no Vault pod is ready in vault-operator-system")
	}
	if err := w.add.Run(t.Context()); err == nil || !strings.Contains(err.Error(), "no Vault pod is ready") || strings.Contains(err.Error(), "does not know") {
		t.Errorf("got %v", err)
	}
	w.Fail("auth/jwt-agent-prod/login", 503)
	w.answer("y\n")
	w.add.Vault = newWorldVault(w)
	if err := w.add.Run(t.Context()); err == nil || strings.Contains(err.Error(), "does not know") {
		t.Errorf("got %v", err)
	}
}

// The agent reads the CA at its start alone.
func TestAddRestartsAnAgentThatHadAnotherCA(t *testing.T) {
	w := newWorld(t)
	w.arrives = false
	d := agentDeployment("prod")
	_ = w.remote.Tracker().Add(d)
	away := agentPod(false, "")
	away.Name = "argocd-agent-agent-old"
	_ = w.remote.Tracker().Add(away)
	w.placeCertificate([]byte("expired"))
	w.helm.Handle = func(c runner.Cmd) error {
		if c.Args[0] == "upgrade" {
			w.vsoTakesOver()
			_ = w.remote.Tracker().Add(agentPod(true, ""))
			return nil
		}
		return w.runHelm(c)
	}
	if err := w.add.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := w.remote.CoreV1().Pods(ns).Get(t.Context(), away.Name, metav1.GetOptions{}); err == nil {
		t.Error("the pod that read the old CA still runs")
	}
}

// VSO does not look at its Secret again before the end of the certificate it
// knows, days after the one placed here has run out.
func TestAddAsksVSOToTakeOverAgain(t *testing.T) {
	w := newWorld(t)
	w.agentRuns("prod")
	w.vsoTakesOver()
	w.add.Timeout = 300 * time.Millisecond
	first := w.IssueFor(t, "prod", 24*time.Hour)
	w.placeCertificate(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: first.Raw}))
	err := w.add.Run(t.Context())
	if err == nil || !strings.Contains(err.Error(), "taken over") {
		t.Errorf("got %v", err)
	}
	o, gerr := w.remDyn.Resource(pkiSecrets).Namespace(ns).Get(t.Context(), ClientSecret, metav1.GetOptions{})
	if gerr != nil || o.GetAnnotations()[renewRequested] == "" {
		t.Errorf("VSO was not asked for another: %v", gerr)
	}
	if n := len(writes(w.remDyn.Actions())); n != 3 { // the two of vsoTakesOver, and one request
		t.Errorf("%d writes, want one request", n)
	}
}

func TestAddSaysWhatDidNotArrive(t *testing.T) {
	w := newWorld(t)
	w.arrives = false
	w.add.Timeout = 300 * time.Millisecond
	err := w.add.Run(t.Context())
	if err == nil || !strings.Contains(err.Error(), "prod-app") || strings.Contains(err.Error(), "other-app") {
		t.Errorf("got %v", err)
	}
}

// The hub may never send an Application it refuses: only its own words help.
func TestAddSaysWhyTheHubKeepsAnApplication(t *testing.T) {
	w := newWorld(t)
	w.arrives = false
	w.add.Timeout = 300 * time.Millisecond
	o, err := w.hubDyn.Resource(applications).Namespace(ns).Get(t.Context(), "prod-app", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	o.Object["status"] = map[string]any{"conditions": []any{map[string]any{"type": "InvalidSpecError", "message": "its project does not allow it"}}}
	if _, err := w.hubDyn.Resource(applications).Namespace(ns).Update(t.Context(), o, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := w.add.Run(t.Context()); err == nil || !strings.Contains(err.Error(), "its project does not allow it") {
		t.Errorf("got %v", err)
	}
}

func TestAddAsksFirst(t *testing.T) {
	w := newWorld(t)
	w.answer("n\n")
	if err := w.add.Run(t.Context()); err == nil || !strings.Contains(err.Error(), "nothing changed") {
		t.Errorf("got %v", err)
	}
	w.untouched("not confirmed")
	if out := w.out.String(); !strings.Contains(out, "prod-ctx") || !strings.Contains(out, "https://prod:6443") {
		t.Errorf("the question does not name the cluster:\n%s", out)
	}
}

func TestAddDryRunChangesNothing(t *testing.T) {
	w := newWorld(t)
	w.add.DryRun = true
	w.answer("")
	if err := w.add.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	w.untouched("--dry-run")
	if !strings.Contains(w.out.String(), "helm upgrade --install argocd-agent") {
		t.Errorf("got\n%s", &w.out)
	}
}

func TestAddNeedsTheValuesKeptElsewhere(t *testing.T) {
	w := newWorld(t)
	keys, _ := w.add.Keys(t.Context())
	r := complete(keys.PEM[0]).with("eu/instance.yaml", "destination: {name: prod}\nvaluesRepoURL: https://git.example.com/eu.git\n")
	delete(r, "eu/values/core/argocd-agent.yaml")
	w.add.Repository = read(t, r, "prod")
	if err := w.add.Run(t.Context()); err == nil || !strings.Contains(err.Error(), "--values") {
		t.Errorf("got %v", err)
	}
	w.add.Values = "/elsewhere/argocd-agent.yaml"
	if err := w.add.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if ran := w.ran(); len(ran) != 1 || !strings.Contains(ran[0], "--values /elsewhere/argocd-agent.yaml") {
		t.Errorf("helm ran %v", ran)
	}
}

func TestAnInterruptIsNotATimeout(t *testing.T) {
	w := newWorld(t)
	w.arrives = false
	w.add.Timeout = time.Hour
	ctx, stop := context.WithCancel(t.Context())
	time.AfterFunc(100*time.Millisecond, stop)
	if err := w.add.Run(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
}
