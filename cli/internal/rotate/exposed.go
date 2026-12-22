package rotate

import (
	"fmt"
	"slices"
	"strings"
)

// Items lists what can be replaced, in the order a run takes: what opens the
// backups outside first, then what opens Vault, then what restarts the nodes
// and what copies for hours.
func Items() []Item {
	return []Item{CloudKey(), VaultRoot(), UnsealKeys(), K3sToken(), ReplicaPasswords()}
}

// Pick returns the items named, each once, in the order a run takes.
func Pick(names []string) ([]Item, error) {
	var out []Item
	var known []string
	for _, it := range Items() {
		known = append(known, it.Name)
		if slices.Contains(names, it.Name) {
			out = append(out, it)
		}
	}
	for _, name := range names {
		if !slices.Contains(known, name) {
			return nil, fmt.Errorf("no item is called %q: use %s", name, strings.Join(known, ", "))
		}
	}
	return out, nil
}

const leftClusterCA = "the cluster CA: k3s certificate rotate-ca, the only thing that ends a leaked admin kubeconfig"

// exposures says, for each thing that can leak, what a run replaces and what
// it leaves to do by hand.
var exposures = []struct {
	name        string
	items, left []string
}{
	{name: "cloud-key", items: []string{"cloud-key"}},
	{name: "vault-root", items: []string{"vault-root"}, left: []string{
		"every value stored in Vault: whoever held the token could read them all",
	}},
	{name: "unseal-keys", items: []string{"unseal-keys"}},
	{name: "bundle", items: []string{"cloud-key", "vault-root", "unseal-keys", k3sToken, replicaPasswords}, left: []string{
		"every Kubernetes Secret and the cluster CA: the etcd snapshots on the replica hold them, and the bundle opens those",
	}},
	{name: k3sToken, items: []string{k3sToken}, left: []string{
		leftClusterCA + ": the token gives its key to whoever asks a server",
	}},
	{name: "kubeconfig", left: []string{
		leftClusterCA + "; for a kubeconfig made by the k3s/users role, remove its role bindings instead",
	}},
}

// Exposures lists the words Reach knows.
func Exposures() []string {
	var out []string
	for _, e := range exposures {
		out = append(out, e.name)
	}
	return out
}

// Reach says what to replace when leaked got out, and what is then still
// exposed.
func Reach(leaked string) (items, left []string, err error) {
	for _, e := range exposures {
		if e.name == leaked {
			return e.items, e.left, nil
		}
	}
	return nil, nil, fmt.Errorf("%q is not something this command knows: use %s", leaked, strings.Join(Exposures(), ", "))
}
