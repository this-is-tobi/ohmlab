package rotate

import (
	"slices"
	"strings"
	"testing"
)

func names(items []Item) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.Name)
	}
	return out
}

func TestReach(t *testing.T) {
	all := []string{"cloud-key", "vault-root", "unseal-keys", "k3s-token", "replica-passwords"}
	for leaked, want := range map[string]struct {
		items []string
		left  []string // a word of each thing left, in order
	}{
		"cloud-key":   {items: []string{"cloud-key"}},
		"vault-root":  {items: []string{"vault-root"}, left: []string{"every value stored in Vault"}},
		"unseal-keys": {items: []string{"unseal-keys"}},
		"bundle":      {items: all, left: []string{"every Kubernetes Secret and the cluster CA"}},
		"k3s-token":   {items: []string{"k3s-token"}, left: []string{"cluster CA"}},
		"kubeconfig":  {left: []string{"cluster CA"}},
	} {
		items, left, err := Reach(leaked, false)
		if err != nil {
			t.Errorf("%s: %v", leaked, err)
		}
		if !slices.Equal(items, want.items) {
			t.Errorf("%s rotates %v, want %v", leaked, items, want.items)
		}
		if len(left) != len(want.left) {
			t.Errorf("%s leaves %q, want %d things", leaked, left, len(want.left))
			continue
		}
		for i, word := range want.left {
			if !strings.Contains(left[i], word) {
				t.Errorf("%s leaves %q, want it to say %q", leaked, left[i], word)
			}
		}
	}
	_, _, err := Reach("passport", false)
	if err == nil {
		t.Fatal("an unknown word is not an error")
	}
	for _, word := range []string{"cloud-key", "vault-root", "unseal-keys", "bundle", "k3s-token", "remote-cluster", "kubeconfig"} {
		if !strings.Contains(err.Error(), word) {
			t.Errorf("the error does not offer %s: %v", word, err)
		}
	}
}

func TestItemsRunInRevocationOrderWhateverTheArguments(t *testing.T) {
	items, err := Pick([]string{"unseal-keys", "cloud-key", "unseal-keys"})
	if err != nil || !slices.Equal(names(items), []string{"cloud-key", "unseal-keys"}) {
		t.Errorf("%v, %v", names(items), err)
	}
	if _, err := Pick([]string{"vault-root", "door"}); err == nil || !strings.Contains(err.Error(), "door") || !strings.Contains(err.Error(), "unseal-keys") {
		t.Errorf("error %v, want one naming the unknown item and the known ones", err)
	}
	if got := names(Items()); !slices.Equal(got, []string{"cloud-key", "vault-root", "unseal-keys", "agent-certificates", "k3s-token", "replica-passwords"}) {
		t.Errorf("order %v", got)
	}
}
