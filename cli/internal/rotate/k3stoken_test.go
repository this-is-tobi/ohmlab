package rotate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

const clusterCA = "-----BEGIN CERTIFICATE-----\nbGFi\n-----END CERTIFICATE-----\n"

// tokenOf is a k3s token of the cluster whose CA is ca.
func tokenOf(ca, password string) string {
	sum := sha256.Sum256([]byte(ca))
	return "K10" + hex.EncodeToString(sum[:]) + "::server:" + password
}

// playedOn is a cluster of nodes of that version, and a playbook that replaces
// the token in the file it keeps by next. played counts its runs.
func playedOn(t *testing.T, version, now, next string) (env Env, out *bytes.Buffer, played *int) {
	t.Helper()
	env, out = screen()
	env.Kube = fake.NewClientset(
		&corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "a"}, Status: corev1.NodeStatus{NodeInfo: corev1.NodeSystemInfo{KubeletVersion: version}}},
		&corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Namespace: "kube-system", Name: "kube-root-ca.crt"}, Data: map[string]string{"ca.crt": clusterCA}},
	)
	file := filepath.Join(t.TempDir(), ".k3sToken")
	if err := os.WriteFile(file, []byte(now), 0o600); err != nil {
		t.Fatal(err)
	}
	played = new(int)
	env.Nodes = Nodes{
		TokenFile: file,
		Play:      "ansible-playbook site.yml",
		Check:     func() error { return nil },
		Rotate: func(context.Context) error {
			*played++
			return os.WriteFile(file, []byte(next), 0o600)
		},
	}
	return env, out, played
}

func TestK3sTokenRunsThePlayAndTheTokenChanges(t *testing.T) {
	env, out, played := playedOn(t, "v1.36.7+k3s1", tokenOf(clusterCA, "one"), tokenOf(clusterCA, "two"))
	steps, err := K3sToken().Describe(t.Context(), env)
	if err != nil {
		t.Fatal(err)
	}
	if *played != 0 {
		t.Fatal("the plan ran the play")
	}
	for _, want := range []string{"ansible-playbook site.yml", "one at a time"} {
		if !strings.Contains(strings.Join(steps, "\n"), want) {
			t.Errorf("the plan does not say %q: %q", want, steps)
		}
	}
	if err := K3sToken().Run(t.Context(), env); err != nil {
		t.Fatal(err)
	}
	if *played != 1 || strings.Contains(out.String(), "earlier run") {
		t.Errorf("played %d times:\n%s", *played, out)
	}
}

func TestAClusterThatIsNotK3sIsLeftAlone(t *testing.T) {
	env, out, played := playedOn(t, "v1.36.7-eks-1", "", "")
	env.Nodes.Check = func() error { return errors.New("no playbook") }
	steps, err := K3sToken().Describe(t.Context(), env)
	if err != nil || len(steps) != 1 || !strings.Contains(steps[0], "nothing") {
		t.Errorf("plan %q, %v", steps, err)
	}
	if err := K3sToken().Run(t.Context(), env); err != nil {
		t.Fatal(err)
	}
	if *played != 0 || !strings.Contains(out.String(), "Nothing to do") {
		t.Errorf("played %d times:\n%s", *played, out)
	}
}

// What cannot work is known before anything changes, and the run looks again:
// the plan may be hours old.
func TestK3sTokenStopsBeforeThePlay(t *testing.T) {
	for name, tt := range map[string]struct {
		edit func(*Env)
		want string
	}{
		"the token of another cluster": {want: "another cluster", edit: func(e *Env) {
			_ = os.WriteFile(e.Nodes.TokenFile, []byte(tokenOf("another CA", "one")), 0o600)
		}},
		"no token file": {want: "k3s-masters", edit: func(e *Env) { _ = os.Remove(e.Nodes.TokenFile) }},
		"an empty token file": {want: "k3s-masters", edit: func(e *Env) {
			_ = os.WriteFile(e.Nodes.TokenFile, []byte("\n"), 0o600)
		}},
		"a play that cannot run": {want: "no playbook", edit: func(e *Env) {
			e.Nodes.Check = func() error { return errors.New("no playbook") }
		}},
	} {
		t.Run(name, func(t *testing.T) {
			env, _, played := playedOn(t, "v1.36.7+k3s1", tokenOf(clusterCA, "one"), tokenOf(clusterCA, "two"))
			tt.edit(&env)
			if _, err := K3sToken().Describe(t.Context(), env); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("plan: error %v, want one saying %q", err, tt.want)
			}
			if err := K3sToken().Run(t.Context(), env); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("run: error %v, want one saying %q", err, tt.want)
			}
			if *played != 0 {
				t.Error("the play ran")
			}
		})
	}
}

func TestAPlayThatFailsIsAFailure(t *testing.T) {
	env, _, _ := playedOn(t, "v1.36.7+k3s1", tokenOf(clusterCA, "one"), "")
	env.Nodes.Rotate = func(context.Context) error { return errors.New("ansible-playbook exited 2") }
	if err := K3sToken().Run(t.Context(), env); err == nil || !strings.Contains(err.Error(), "exited 2") {
		t.Errorf("error %v", err)
	}
}

// The play finishes a rotation that stopped halfway rather than make a third
// token.
func TestFinishingAnEarlierRunKeepsTheToken(t *testing.T) {
	same := tokenOf(clusterCA, "two")
	env, out, _ := playedOn(t, "v1.36.7+k3s1", same, same)
	if err := K3sToken().Run(t.Context(), env); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "earlier run") {
		t.Errorf("nothing says the token is the one of an earlier run:\n%s", out)
	}
}

func TestK3sTokenPrintsNoToken(t *testing.T) {
	env, out, _ := playedOn(t, "v1.36.7+k3s1", tokenOf(clusterCA, "wordone"), tokenOf("another CA", "wordtwo"))
	steps, _ := K3sToken().Describe(t.Context(), env)
	err := K3sToken().Run(t.Context(), env)
	if err == nil || !strings.Contains(err.Error(), "another cluster") {
		t.Errorf("error %v: the file holds no token of this cluster after the play", err)
	}
	for _, said := range append(steps, out.String(), err.Error()) {
		if strings.Contains(said, "wordone") || strings.Contains(said, "wordtwo") {
			t.Errorf("a token is printed: %s", said)
		}
	}
}
