package agents

import (
	"context"
	"encoding/pem"
	"errors"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/this-is-tobi/ohmlab/cli/internal/vault"
	"github.com/this-is-tobi/ohmlab/cli/internal/vault/vaulttest"
)

func agentPod(ready bool, reason string) *corev1.Pod {
	p := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "argocd-agent-agent-1", Namespace: ns, Labels: map[string]string{"app.kubernetes.io/name": "argocd-agent-agent"}}}
	p.Status.Phase = corev1.PodRunning
	p.Status.ContainerStatuses = []corev1.ContainerStatus{{Ready: ready}}
	p.Status.Conditions = []corev1.PodCondition{{Type: corev1.PodReady, Status: map[bool]corev1.ConditionStatus{true: corev1.ConditionTrue, false: corev1.ConditionFalse}[ready]}}
	if reason != "" {
		p.Status.Phase = corev1.PodPending
		p.Status.ContainerStatuses[0].State.Waiting = &corev1.ContainerStateWaiting{Reason: reason}
	}
	return p
}

func agentDeployment(cluster string) *appsv1.Deployment {
	return &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: "argocd-agent-agent", Namespace: ns, Labels: map[string]string{agentName: cluster}}}
}

func TestARemoteSaysWhichClusterItsAgentIs(t *testing.T) {
	got, err := Remote{Kube: fake.NewClientset(), Namespace: ns}.Cluster(t.Context())
	if err != nil || got != "" {
		t.Errorf("without an agent: got %q and %v", got, err)
	}
	got, err = Remote{Kube: fake.NewClientset(agentDeployment("prod")), Namespace: ns}.Cluster(t.Context())
	if err != nil || got != "prod" {
		t.Errorf("got %q and %v, want prod", got, err)
	}
}

func TestFindTheAgentWhereverItIs(t *testing.T) {
	elsewhere := agentDeployment("prod")
	elsewhere.Namespace = "tools"
	other := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: "argocd-server", Namespace: "argocd"}}
	got, name, err := Find(t.Context(), fake.NewClientset(elsewhere, other), dynamicWith())
	if err != nil || name != "prod" || got.Namespace != "tools" || got.Kube == nil || got.Dynamic == nil {
		t.Errorf("got %+v, %q and %v", got, name, err)
	}
	if _, _, err := Find(t.Context(), fake.NewClientset(other), dynamicWith()); err == nil || !strings.Contains(err.Error(), "no agent runs there") {
		t.Errorf("without an agent: %v", err)
	}
	if _, _, err := Find(t.Context(), fake.NewClientset(elsewhere, agentDeployment("eu")), dynamicWith()); err == nil || !strings.Contains(err.Error(), "eu") || !strings.Contains(err.Error(), "prod") {
		t.Errorf("with two agents: %v", err)
	}
}

// A probe takes its time to see that the hub refuses the agent, so one good
// answer says nothing.
func TestConnectedForGoodNeedsAStretch(t *testing.T) {
	poll = time.Millisecond
	kube := fake.NewClientset(agentPod(true, ""))
	r := Remote{Kube: kube, Namespace: ns}
	looks := 0
	var refused time.Time
	kube.PrependReactor("list", "pods", func(k8stesting.Action) (bool, runtime.Object, error) {
		looks++
		// Ready, then refused, then back.
		if looks == 6 {
			refused = time.Now()
		}
		return true, &corev1.PodList{Items: []corev1.Pod{*agentPod(looks < 3 || looks > 6, "")}}, nil
	})
	const stretch = 30 * time.Millisecond
	if err := r.StaysConnected(t.Context(), stretch); err != nil {
		t.Fatal(err)
	}
	if refused.IsZero() || time.Since(refused) < stretch {
		t.Errorf("settled %s after the last refusal, at look %d", time.Since(refused), looks)
	}

	away := Remote{Kube: fake.NewClientset(agentPod(false, "")), Namespace: ns}
	ctx, stop := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer stop()
	if err := away.StaysConnected(ctx, stretch); err == nil || !strings.Contains(err.Error(), "does not reach the hub") {
		t.Errorf("an agent that is away: %v", err)
	}
	// Interrupted while all was well: there is no reason of the agent's to give.
	ctx, stop = context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer stop()
	if err := (Remote{Kube: fake.NewClientset(agentPod(true, "")), Namespace: ns}).StaysConnected(ctx, time.Hour); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a stretch cut short: %v", err)
	}
}

func TestConnectedSaysWhyNot(t *testing.T) {
	leaving := agentPod(true, "")
	leaving.DeletionTimestamp = &metav1.Time{Time: time.Now()}
	for name, tc := range map[string]struct {
		pods []runtime.Object
		want string
	}{
		"connected":          {[]runtime.Object{agentPod(true, "")}, ""},
		"the hub is away":    {[]runtime.Object{agentPod(false, "")}, "does not reach the hub"},
		"no pod":             {nil, "no agent runs"},
		"only a leaving pod": {[]runtime.Object{leaving}, "no agent runs"},
		"no image":           {[]runtime.Object{agentPod(false, "ImagePullBackOff")}, "ImagePullBackOff"},
	} {
		err := Remote{Kube: fake.NewClientset(tc.pods...), Namespace: ns}.Connected(t.Context())
		if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%s: got %v, want %q", name, err, tc.want)
		}
	}
}

// synced gives a VaultPKISecret the status VSO writes.
func synced(o *unstructured.Unstructured, serial string, valid bool, message string) *unstructured.Unstructured {
	o = o.DeepCopy()
	o.Object["status"] = map[string]any{"serialNumber": serial, "valid": valid, "conditions": []any{
		map[string]any{"type": "SecretSynced", "status": map[bool]string{true: "True", false: "False"}[valid], "message": message}}}
	return o
}

func TestTheCertificateInUseIsVSOsOnlyWhenItIssuedIt(t *testing.T) {
	s := vaulttest.New(t, vaulttest.Options{})
	s.AddAgentCluster(t, "prod")
	mine, theirs := s.IssueFor(t, "prod", time.Hour), s.IssueFor(t, "prod", time.Hour)
	secret := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: ClientSecret, Namespace: ns}, Data: map[string][]byte{
		"tls.crt": pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: mine.Raw})}}
	object := pkiSecret(ClientSecret, nil)
	for name, tc := range map[string]struct {
		objs []runtime.Object
		want bool
		why  string
	}{
		"VSO's":      {[]runtime.Object{synced(object, vault.SerialNumber(mine), true, "")}, true, ""},
		"another":    {[]runtime.Object{synced(object, vault.SerialNumber(theirs), true, "")}, false, "not taken over"},
		"refused":    {[]runtime.Object{synced(object, "", false, "permission denied")}, false, "permission denied"},
		"not yet":    {[]runtime.Object{object}, false, "has not answered"},
		"no request": {nil, false, "not arrived"},
	} {
		got, why, err := Remote{Kube: fake.NewClientset(secret), Dynamic: dynamicWith(tc.objs...), Namespace: ns}.CertificateFromVSO(t.Context())
		if err != nil || got != tc.want || !strings.Contains(why, tc.why) {
			t.Errorf("%s: got %v, %q and %v", name, got, why, err)
		}
	}
}

// vso answers a change of annotation as VSO does: with another certificate.
func vso(t *testing.T, dyn dynamic.Interface, name, serial string, valid bool, message string) {
	t.Helper()
	go func() {
		for t.Context().Err() == nil {
			o, err := dyn.Resource(pkiSecrets).Namespace(ns).Get(t.Context(), name, metav1.GetOptions{})
			if err == nil && o.GetAnnotations()[renewRequested] != "" {
				_, _ = dyn.Resource(pkiSecrets).Namespace(ns).Update(t.Context(), synced(o, serial, valid, message), metav1.UpdateOptions{})
				return
			}
			time.Sleep(time.Millisecond)
		}
	}()
}

func TestRenewWaitsForAnotherCertificate(t *testing.T) {
	poll = time.Millisecond
	dyn := dynamicWith(synced(pkiSecret(ClientSecret, nil), "aa:01", true, ""))
	vso(t, dyn, ClientSecret, "aa:02", true, "")
	got, err := Renew(t.Context(), dyn, ns, ClientSecret, time.Now())
	if err != nil || got != "aa:02" {
		t.Errorf("got %q and %v, want aa:02", got, err)
	}
}

func TestSerialIsTheCertificateInUse(t *testing.T) {
	dyn := dynamicWith(synced(pkiSecret("cluster-prod", nil), "aa:01", true, ""), pkiSecret("cluster-new", nil))
	for name, want := range map[string]string{"cluster-prod": "aa:01", "cluster-new": ""} {
		if got, err := Serial(t.Context(), dyn, ns, name); err != nil || got != want {
			t.Errorf("%s: got %q and %v, want %q", name, got, err, want)
		}
	}
	if _, err := Serial(t.Context(), dyn, ns, "gone"); err == nil {
		t.Error("no certificate, and no error")
	}
}

func TestARenewalThatDoesNotComeSaysWhy(t *testing.T) {
	poll = time.Millisecond
	dyn := dynamicWith(synced(pkiSecret(ClientSecret, nil), "aa:01", true, ""))
	vso(t, dyn, ClientSecret, "aa:01", false, "Vault is sealed")
	ctx, stop := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer stop()
	if _, err := Renew(ctx, dyn, ns, ClientSecret, time.Now()); err == nil || !strings.Contains(err.Error(), "Vault is sealed") {
		t.Errorf("got %v", err)
	}
	if _, err := Renew(t.Context(), dynamicWith(), ns, ClientSecret, time.Now()); err == nil {
		t.Error("nothing to renew, and no error")
	}
}
