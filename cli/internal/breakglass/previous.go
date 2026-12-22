package breakglass

import (
	"maps"
	"regexp"
	"slices"
	"strconv"
	"time"
)

// Names `ohmlab rotate` gives, in bank-vaults' Secret, to the unseal keys that
// are not the ones in use.
const (
	// NextPrefix is put before a new key until Vault has switched to it.
	NextPrefix = "next-"
	// KeepUnsealKeys is how long replaced keys stay: a snapshot of Vault opens
	// only with the keys of its day, and one lives 30 days in the store, then
	// 30 more as an old version on the cloud replica.
	KeepUnsealKeys = 60 * 24 * time.Hour

	stamp = "20060102T150405Z"
)

var previousKey = regexp.MustCompile(`^previous-(\d{8}T\d{6}Z)-vault-unseal-(\d+)$`)

// PreviousKeys is a set of unseal keys that is no longer in use.
type PreviousKeys struct {
	Rotated    string   `json:"rotated"`
	KeepUntil  string   `json:"keepUntil"`
	UnsealKeys []string `json:"unsealKeys"`
}

// PreviousToken is a k3s token that is no longer in use.
type PreviousToken struct {
	Rotated   string `json:"rotated"`
	KeepUntil string `json:"keepUntil"`
	Token     string `json:"token"`
}

// ReplacedToken is token once replaced at that time. An etcd snapshot restores
// only with the token of its day, and is kept as long as one of Vault.
func ReplacedToken(token string, at time.Time) PreviousToken {
	return PreviousToken{Rotated: at.UTC().Format(time.RFC3339), KeepUntil: at.UTC().Add(KeepUnsealKeys).Format(time.RFC3339), Token: token}
}

// PreviousPrefix is put before a key replaced at that time.
func PreviousPrefix(rotated time.Time) string {
	return "previous-" + rotated.UTC().Format(stamp) + "-"
}

// Expired reports whether key names a replaced unseal key no backup needs.
func Expired(key string, now time.Time) bool {
	rotated, _, ok := parsePrevious(key)
	return ok && !now.Before(rotated.Add(KeepUnsealKeys))
}

func parsePrevious(key string) (rotated time.Time, n int, ok bool) {
	m := previousKey.FindStringSubmatch(key)
	if m == nil {
		return time.Time{}, 0, false
	}
	rotated, err := time.Parse(stamp, m[1])
	if err != nil {
		return time.Time{}, 0, false
	}
	n, err = strconv.Atoi(m[2])
	return rotated, n, err == nil
}

// previousKeys lists the replaced sets a Secret holds, newest first.
func previousKeys(data map[string][]byte) []PreviousKeys {
	sets := map[time.Time]map[int]string{}
	for k, v := range data {
		rotated, n, ok := parsePrevious(k)
		if !ok {
			continue
		}
		if sets[rotated] == nil {
			sets[rotated] = map[int]string{}
		}
		sets[rotated][n] = string(v)
	}
	var out []PreviousKeys
	for _, rotated := range slices.SortedFunc(maps.Keys(sets), func(a, b time.Time) int { return b.Compare(a) }) {
		set := PreviousKeys{Rotated: rotated.Format(time.RFC3339), KeepUntil: rotated.Add(KeepUnsealKeys).Format(time.RFC3339)}
		for _, n := range slices.Sorted(maps.Keys(sets[rotated])) {
			set.UnsealKeys = append(set.UnsealKeys, sets[rotated][n])
		}
		out = append(out, set)
	}
	return out
}
