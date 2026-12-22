package breakglass

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	"sigs.k8s.io/yaml"
)

var t0 = time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)

func unsealSecret(keys ...string) *corev1.Secret {
	data := map[string][]byte{"vault-root": []byte("root-token"), "vault-test": []byte("x")}
	for _, k := range keys {
		data[k] = []byte("key-" + strings.TrimPrefix(k, "vault-unseal-"))
	}
	return &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Namespace: "vault-operator-system", Name: "vault-unseal-keys"}, Data: data}
}

// replica is a store's replica ConfigMap and its two Secrets, as the rustfs chart renders them.
func replica(ns, store string) []runtime.Object {
	return []runtime.Object{
		&corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: "rustfs-replica", Labels: map[string]string{"ohmlab.fr/replica": "true"}},
			Data: map[string]string{
				"store": store, "provider": "Scaleway", "endpoint": "https://s3.fr-par.scw.cloud", "region": "fr-par",
				"bucket": "cloud-" + store, "prefix": "homelab", "storageClass": "", "filenameEncryption": "standard",
				"directoryNameEncryption": "true", "targetSecret": "rustfs-replica-target", "cryptSecret": "rustfs-replica-crypt",
				"replicate.sh": "#!/bin/sh",
			},
		},
		&corev1.Secret{ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: "rustfs-replica-target"},
			Data: map[string][]byte{"ACCESS_KEY": []byte("AK-" + store), "SECRET_KEY": []byte("SK-" + store)}},
		&corev1.Secret{ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: "rustfs-replica-crypt"},
			Data: map[string][]byte{"PASSWORD": []byte("P1-" + store), "PASSWORD2": []byte("P2-" + store)}},
	}
}

func noK3s() Options { return Options{NoK3s: true, Now: func() time.Time { return t0 }} }

func TestCollectReadsVaultAndEachReplica(t *testing.T) {
	var twelve []string
	for i := range 12 {
		twelve = append(twelve, "vault-unseal-"+strconv.Itoa(i))
	}
	b, err := Collect(t.Context(), fake.NewClientset(unsealSecret(twelve...)), "homelab", noK3s())
	if err != nil {
		t.Fatal(err)
	}
	if b.Cluster != "homelab" || b.Generated != "2026-11-20T12:00:00Z" {
		t.Errorf("cluster %q, generated %q", b.Cluster, b.Generated)
	}
	if b.Vault.RootToken != "root-token" {
		t.Error("the root token is not the Secret's")
	}
	if got := strings.Join(b.Vault.UnsealKeys[9:], " "); got != "key-9 key-10 key-11" {
		t.Errorf("unseal keys end %q: want them in numeric order", got)
	}
	_, err = Collect(t.Context(), fake.NewClientset(unsealSecret("vault-unseal-0", "vault-unseal-2")), "c", noK3s())
	if err == nil || !strings.Contains(err.Error(), "vault-unseal-1") {
		t.Errorf("a hole in the unseal keys must name the missing key, got %v", err)
	}
	b, err = Collect(t.Context(), fake.NewClientset(append([]runtime.Object{unsealSecret("vault-unseal-0", "vault-unseal-1", "vault-unseal-2")},
		append(replica("rustfs-z", "zeta"), replica("rustfs-backups", "rustfs-backups")...)...)...), "homelab", noK3s())
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(b.Vault.UnsealKeys, " "); got != "key-0 key-1 key-2" {
		t.Errorf("unseal keys = %q, want them in order", got)
	}
	if len(b.Replicas) != 2 || b.Replicas[0].Store != "rustfs-backups" || b.Replicas[1].Store != "zeta" {
		t.Fatalf("replicas = %+v, want two sorted by store", b.Replicas)
	}
	r := b.Replicas[0]
	want := Replica{Store: "rustfs-backups", Namespace: "rustfs-backups", Provider: "Scaleway", Endpoint: "https://s3.fr-par.scw.cloud",
		Region: "fr-par", Bucket: "cloud-rustfs-backups", Prefix: "homelab", AccessKey: "AK-rustfs-backups", SecretKey: "SK-rustfs-backups",
		CryptPassword: "P1-rustfs-backups", CryptPassword2: "P2-rustfs-backups", FilenameEncryption: "standard", DirectoryNameEncryption: "true"}
	r.Rclone = ""
	if r != want {
		t.Errorf("replica = %+v\nwant      %+v", r, want)
	}
	for _, s := range []string{"RCLONE_CONFIG_CRYPT_REMOTE=replica:cloud-rustfs-backups/homelab", "RCLONE_CONFIG_REPLICA_PROVIDER='Scaleway'", "rclone obscure -", "'P1-rustfs-backups'"} {
		if !strings.Contains(b.Replicas[0].Rclone, s) {
			t.Errorf("the rclone snippet lacks %q:\n%s", s, b.Replicas[0].Rclone)
		}
	}
}

func TestAMissingPieceFailsAndNamesIt(t *testing.T) {
	full := func() []runtime.Object {
		return append([]runtime.Object{unsealSecret("vault-unseal-0")}, replica("rustfs-backups", "rustfs-backups")...)
	}
	for _, tt := range []struct {
		name string
		edit func([]runtime.Object) []runtime.Object
		want []string
	}{
		{"no unseal Secret", func(o []runtime.Object) []runtime.Object { return o[1:] }, []string{"vault-operator-system/vault-unseal-keys"}},
		{"no root token", func(o []runtime.Object) []runtime.Object { delete(o[0].(*corev1.Secret).Data, "vault-root"); return o }, []string{"vault-root"}},
		{"no unseal key", func(o []runtime.Object) []runtime.Object {
			delete(o[0].(*corev1.Secret).Data, "vault-unseal-0")
			return o
		}, []string{"vault-unseal"}},
		{"a crypt password missing", func(o []runtime.Object) []runtime.Object { delete(o[3].(*corev1.Secret).Data, "PASSWORD2"); return o }, []string{"rustfs-backups/rustfs-replica-crypt", "PASSWORD2"}},
		{"no target Secret", func(o []runtime.Object) []runtime.Object { return append(o[:2], o[3]) }, []string{"rustfs-backups/rustfs-replica-target"}},
		{"a setting missing", func(o []runtime.Object) []runtime.Object { delete(o[1].(*corev1.ConfigMap).Data, "bucket"); return o }, []string{"rustfs-backups/rustfs-replica", "bucket"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Collect(t.Context(), fake.NewClientset(tt.edit(full())...), "c", noK3s())
			if err == nil {
				t.Fatal("want an error")
			}
			for _, w := range tt.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("the error %q does not name %s", err, w)
				}
			}
			for _, secret := range []string{"root-token", "key-0", "AK-", "SK-", "P1-", "P2-"} {
				if strings.Contains(err.Error(), secret) {
					t.Errorf("the error carries a value: %q", err)
				}
			}
		})
	}
}

func TestTheK3sTokenIsRequiredOrExplicitlyLeftOut(t *testing.T) {
	cs := func() *fake.Clientset { return fake.NewClientset(unsealSecret("vault-unseal-0")) }
	if _, err := Collect(t.Context(), cs(), "c", Options{}); err == nil ||
		!strings.Contains(err.Error(), "--k3s-token-file") || !strings.Contains(err.Error(), "--no-k3s") {
		t.Errorf("neither flag must fail, naming both: %v", err)
	}
	b, err := Collect(t.Context(), cs(), "c", noK3s())
	if err != nil || b.K3s != nil {
		t.Errorf("--no-k3s leaves the section out: %+v %v", b.K3s, err)
	}
	file := filepath.Join(t.TempDir(), ".k3sToken")
	if err := os.WriteFile(file, []byte("K10abc::server:secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	b, err = Collect(t.Context(), cs(), "c", Options{K3sTokenFile: file})
	if err != nil || b.K3s == nil || b.K3s.Token != "K10abc::server:secret" {
		t.Errorf("the token file, trimmed: %+v %v", b.K3s, err)
	}
	if _, err := Collect(t.Context(), cs(), "c", Options{K3sTokenFile: filepath.Join(t.TempDir(), "none")}); err == nil {
		t.Error("a token file that does not exist must fail")
	}
}

func TestWriteIsYAMLWithEverySection(t *testing.T) {
	b, err := Collect(t.Context(), fake.NewClientset(append([]runtime.Object{unsealSecret("vault-unseal-0")}, replica("rustfs-backups", "rustfs-backups")...)...), "homelab", noK3s())
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := Write(b, &buf); err != nil {
		t.Fatal(err)
	}
	var back map[string]any
	if err := yaml.Unmarshal(buf.Bytes(), &back); err != nil {
		t.Fatalf("not YAML: %v", err)
	}
	for _, k := range []string{"generated", "cluster", "vault", "replicas"} {
		if _, ok := back[k]; !ok {
			t.Errorf("no %s section", k)
		}
	}
	if _, ok := back["k3s"]; ok {
		t.Error("a k3s section with --no-k3s")
	}
}

// A snapshot of Vault opens only with the unseal keys of its day, so the
// bundle carries every set a snapshot still kept somewhere may need.
func TestPreviousKeysTravelInTheBundle(t *testing.T) {
	s := unsealSecret("vault-unseal-0", "vault-unseal-1")
	for _, day := range []int{1, 15} {
		prefix := PreviousPrefix(time.Date(2026, 11, day, 8, 30, 0, 0, time.UTC))
		for i := range 2 {
			s.Data[prefix+"vault-unseal-"+strconv.Itoa(i)] = []byte("day" + strconv.Itoa(day) + "-" + strconv.Itoa(i))
		}
	}
	b, err := Collect(t.Context(), fake.NewClientset(s), "c", noK3s())
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(b.Vault.UnsealKeys, " "); got != "key-0 key-1" {
		t.Errorf("unseal keys = %q: the keys in use only", got)
	}
	want := []PreviousKeys{
		{Rotated: "2026-11-15T08:30:00Z", KeepUntil: "2027-01-14T08:30:00Z", UnsealKeys: []string{"day15-0", "day15-1"}},
		{Rotated: "2026-11-01T08:30:00Z", KeepUntil: "2026-12-31T08:30:00Z", UnsealKeys: []string{"day1-0", "day1-1"}},
	}
	if !reflect.DeepEqual(b.Vault.PreviousUnsealKeys, want) {
		t.Errorf("previous keys = %+v\nwant            %+v", b.Vault.PreviousUnsealKeys, want)
	}
}

// Halfway through a rotation nobody knows yet which set Vault takes: a bundle
// made then could hold the wrong one.
func TestAHalfDoneRotationRefusesABundle(t *testing.T) {
	s := unsealSecret("vault-unseal-0")
	s.Data[NextPrefix+"vault-unseal-0"] = []byte("staged-key")
	_, err := Collect(t.Context(), fake.NewClientset(s), "c", noK3s())
	if err == nil || !strings.Contains(err.Error(), "ohmlab rotate --resume") {
		t.Fatalf("error %v, want one naming ohmlab rotate --resume", err)
	}
	if strings.Contains(err.Error(), "staged-key") {
		t.Errorf("the error carries a value: %q", err)
	}
}

// New passwords come with a prefix of their own, from the same Secret: the
// ConfigMap keeps the one the store began with.
func TestTheBundleTakesThePrefixTheJobUses(t *testing.T) {
	for _, tt := range []struct{ name, prefix, want string }{
		{"replaced", "homelab-2", "homelab-2"}, {"never replaced", "", "homelab"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			o := replica("ns", "s")
			o[2].(*corev1.Secret).Data["PREFIX"] = []byte(tt.prefix)
			b, err := Collect(t.Context(), fake.NewClientset(append(o, unsealSecret("vault-unseal-0"))...), "c", noK3s())
			if err != nil {
				t.Fatal(err)
			}
			r := b.Replicas[0]
			if r.Prefix != tt.want || !strings.Contains(r.Rclone, "RCLONE_CONFIG_CRYPT_REMOTE=replica:cloud-s/"+tt.want+"\n") {
				t.Errorf("prefix %q, want %q, in the lines too:\n%s", r.Prefix, tt.want, r.Rclone)
			}
			if r.Previous != nil {
				t.Errorf("no copy is being replaced: %+v", r.Previous)
			}
		})
	}
}

// Until the copy under the new passwords is complete, the other one is the
// backup.
func TestAReplicaBetweenTwoPasswordsCarriesBoth(t *testing.T) {
	objects := func() []runtime.Object {
		o := append(replica("ns", "s"), unsealSecret("vault-unseal-0"))
		for k, v := range map[string]string{"PREFIX": "homelab-2", "PREVIOUS_PREFIX": "homelab", "PREVIOUS_PASSWORD": "OLD1", "PREVIOUS_PASSWORD2": "OLD2"} {
			o[2].(*corev1.Secret).Data[k] = []byte(v)
		}
		return o
	}
	b, err := Collect(t.Context(), fake.NewClientset(objects()...), "c", noK3s())
	if err != nil {
		t.Fatal(err)
	}
	p := b.Replicas[0].Previous
	if p == nil || p.Prefix != "homelab" || p.CryptPassword != "OLD1" || p.CryptPassword2 != "OLD2" {
		t.Fatalf("previous = %+v", p)
	}
	for _, s := range []string{"RCLONE_CONFIG_CRYPT_REMOTE=replica:cloud-s/homelab\n", "'OLD1'", "'OLD2'", "'AK-s'"} {
		if !strings.Contains(p.Rclone, s) {
			t.Errorf("the previous copy's lines lack %q:\n%s", s, p.Rclone)
		}
	}
	if strings.Contains(p.Rclone, "P1-s") {
		t.Error("the previous copy's lines carry the new password")
	}

	o := objects()
	delete(o[2].(*corev1.Secret).Data, "PREVIOUS_PASSWORD2")
	if _, err := Collect(t.Context(), fake.NewClientset(o...), "c", noK3s()); err == nil || !strings.Contains(err.Error(), "PREVIOUS_PASSWORD2") {
		t.Errorf("a previous copy without a password must fail and name the key: %v", err)
	}
}

// The token file is found through the workspace, the cluster through the
// kubeconfig: nothing else ties the two together.
func TestATokenOfAnotherClusterIsRefused(t *testing.T) {
	hash := func(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
	leaf, root := []byte("leaf-der"), []byte("root-der")
	one := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: root})
	chain := append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leaf}), one...)
	for _, tt := range []struct {
		name, token string
		ca          []byte
		ok          bool
	}{
		{"its own", "K10" + hash(one) + "::server:hidden", one, true},
		{"its own, of a chain", "K10" + hash(root) + "::server:hidden", chain, true},
		{"another's", "K10" + hash([]byte("other")) + "::server:hidden", one, false},
		{"without a hash", "hidden", one, true},
		{"a cluster that publishes no CA", "K10" + hash(one) + "::server:hidden", nil, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			o := []runtime.Object{unsealSecret("vault-unseal-0")}
			if tt.ca != nil {
				o = append(o, &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Namespace: "kube-system", Name: "kube-root-ca.crt"}, Data: map[string]string{"ca.crt": string(tt.ca)}})
			}
			file := filepath.Join(t.TempDir(), ".k3sToken")
			if err := os.WriteFile(file, []byte(tt.token), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := Collect(t.Context(), fake.NewClientset(o...), "c", Options{K3sTokenFile: file})
			switch {
			case tt.ok && err != nil:
				t.Errorf("refused: %v", err)
			case !tt.ok && (err == nil || !strings.Contains(err.Error(), file) || !strings.Contains(err.Error(), "another cluster")):
				t.Errorf("want an error naming the file: %v", err)
			case err != nil && strings.Contains(err.Error(), "hidden"):
				t.Error("the error carries the token")
			}
		})
	}
}

func TestAFailedWriteLeavesNoFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bundle.yaml")
	full := errors.New("no space left on device")
	if err := newFile(path, func(w io.Writer) error { _, _ = w.Write([]byte("half")); return full }); !errors.Is(err, full) {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Errorf("half a bundle is left: %v", err)
	}
	if err := os.WriteFile(path, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(Bundle{}, path); err == nil {
		t.Error("an existing file must be refused")
	}
	if b, _ := os.ReadFile(path); string(b) != "mine" {
		t.Error("an existing file was changed")
	}
}

func TestAReplacedTokenSaysHowLongItIsNeeded(t *testing.T) {
	want := PreviousToken{Rotated: "2026-11-20T12:00:00Z", KeepUntil: "2027-01-19T12:00:00Z", Token: "old"}
	if got := ReplacedToken("old", t0); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
