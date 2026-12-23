package agents

import (
	"strings"
	"testing"
)

const manifests = `
apiVersion: v1
kind: Secret
metadata: {name: argocd-agent-hub-ca}
stringData: {ca.crt: "a certificate"}
---
# only a comment
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: argocd-agent-agent
  labels: {argocd-agent.argoproj-labs.io/agent-name: "prod"}
spec:
  template:
    spec:
      containers:
      - name: agent
        image: quay.io/argoprojlabs/argocd-agent:v0.11.1
        env:
        - {name: ARGOCD_AGENT_NAMESPACE, valueFrom: {fieldRef: {fieldPath: metadata.namespace}}}
        - {name: ARGOCD_AGENT_REMOTE_SERVER, value: "agents.example.com"}
        - {name: ARGOCD_AGENT_REMOTE_PORT, value: "443"}
---
apiVersion: apps/v1
kind: StatefulSet
metadata: {name: argocd-application-controller}
spec:
  template:
    spec:
      containers:
      - {name: application-controller, image: "quay.io/argoproj/argocd:v3.6.7"}
---
apiVersion: secrets.hashicorp.com/v1beta1
kind: VaultConnection
metadata: {name: argocd-agent-hub}
spec: {address: "https://vault.example.com"}
---
apiVersion: secrets.hashicorp.com/v1beta1
kind: VaultAuth
metadata: {name: argocd-agent-hub}
spec:
  method: jwt
  mount: jwt-agent-prod
  jwt: {role: argocd-agent, serviceAccount: argocd-agent-vault, audiences: ["vault"]}
---
apiVersion: secrets.hashicorp.com/v1beta1
kind: VaultPKISecret
metadata: {name: argocd-agent-client-tls}
spec: {mount: pki-agents, role: "prod", commonName: "prod"}
`

func TestReadSettings(t *testing.T) {
	got, err := ReadSettings([]byte(manifests))
	want := Settings{Cluster: "prod", Principal: "agents.example.com:443", Vault: "https://vault.example.com", AuthMount: "jwt-agent-prod", AuthRole: "argocd-agent",
		Audience: "vault", ServiceAccount: "argocd-agent-vault", Mount: "pki-agents", AgentImage: "quay.io/argoprojlabs/argocd-agent:v0.11.1", ArgoCDImage: "quay.io/argoproj/argocd:v3.6.7"}
	if err != nil || got != want {
		t.Errorf("got %+v and %v, want %+v", got, err, want)
	}
}

func TestReadSettingsNeedsACertificateVSORenews(t *testing.T) {
	_, err := ReadSettings([]byte(strings.Split(manifests, "---\napiVersion: secrets.hashicorp.com")[0]))
	if err == nil || !strings.Contains(err.Error(), "certificates.enabled") {
		t.Errorf("got %v", err)
	}
	if _, err := ReadSettings([]byte("kind: ConfigMap\n")); err == nil {
		t.Error("no agent, and no error")
	}
}

func TestVaultsAddressHasAPort(t *testing.T) {
	for address, want := range map[string]string{"https://vault.example.com": "vault.example.com:443", "http://hub:30820/": "hub:30820", "http://[fd00::1]": "[fd00::1]:80", "https://v.example.com:8200/x": "v.example.com:8200"} {
		if got, err := hostPort(address); err != nil || got != want {
			t.Errorf("%s: got %q and %v, want %q", address, got, err, want)
		}
	}
	if _, err := hostPort("vault.example.com"); err == nil {
		t.Error("an address without a scheme is taken")
	}
}
