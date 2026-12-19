package rustfs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
)

type statement struct {
	Effect   string   `json:"Effect"`
	Action   []string `json:"Action"`
	Resource []string `json:"Resource"`
}

type policyDocument struct {
	Version   string      `json:"Version"`
	Statement []statement `json:"Statement"`
}

// An app key never removes object versions or changes its bucket's
// configuration: lifecycle and versioning belong to whoever runs the store.
// Action names are RustFS's (crates/policy/src/policy/action.rs): 1.0 refuses
// AWS's s3:PutLifecycleConfiguration and names it s3:PutBucketLifecycle; 1.1
// takes the latter too, and stores it under AWS's name (see actionAliases).
var deniedActions = []string{
	"s3:BypassGovernanceRetention",
	"s3:DeleteBucket",
	"s3:DeleteBucketPolicy",
	"s3:DeleteObjectVersion",
	"s3:ForceDeleteBucket",
	"s3:PutBucketEncryption",
	"s3:PutBucketLifecycle",
	"s3:PutBucketObjectLockConfiguration",
	"s3:PutBucketPolicy",
	"s3:PutBucketVersioning",
	"s3:PutReplicationConfiguration",
	"s3:ResetBucketReplicationState",
}

// BucketPolicy returns the canned policy that confines an app key to one
// bucket, with access "readWrite" or "readOnly".
func BucketPolicy(bucket, access string) ([]byte, error) {
	return BucketsPolicy([]string{bucket}, access)
}

// BucketsPolicy returns the canned policy that confines a key to the given
// buckets, each named once, with access "readWrite" or "readOnly".
func BucketsPolicy(buckets []string, access string) ([]byte, error) {
	if len(buckets) == 0 {
		return nil, fmt.Errorf("a policy over no bucket")
	}
	var bucketActions, objectActions []string
	switch access {
	case "readWrite":
		bucketActions = []string{"s3:GetBucketLocation", "s3:ListBucket", "s3:ListBucketMultipartUploads"}
		objectActions = []string{"s3:AbortMultipartUpload", "s3:DeleteObject", "s3:GetObject", "s3:ListMultipartUploadParts", "s3:PutObject"}
	case "readOnly":
		bucketActions = []string{"s3:GetBucketLocation", "s3:ListBucket"}
		objectActions = []string{"s3:GetObject"}
	default:
		return nil, fmt.Errorf("access %q: want readWrite or readOnly", access)
	}
	names := slices.Compact(sortedCopy(buckets))
	var bucketARNs, objectARNs, all []string
	for _, b := range names {
		arn := "arn:aws:s3:::" + b
		bucketARNs = append(bucketARNs, arn)
		objectARNs = append(objectARNs, arn+"/*")
		all = append(all, arn, arn+"/*")
	}
	doc := policyDocument{
		Version: "2012-10-17",
		Statement: []statement{
			{Effect: "Allow", Action: sortedCopy(bucketActions), Resource: bucketARNs},
			{Effect: "Allow", Action: sortedCopy(objectActions), Resource: objectARNs},
			{Effect: "Deny", Action: sortedCopy(deniedActions), Resource: all},
		},
	}
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

func sortedCopy(s []string) []string {
	c := slices.Clone(s)
	slices.Sort(c)
	return c
}

// SamePolicy reports whether two policy documents say the same thing: keys
// and statements in any order, actions and resources as sets (a lone string
// being a set of one), and empty values as absent. A store may answer with
// its own layout, and a resync must not rewrite a policy that is right.
func SamePolicy(a, b []byte) bool {
	ca, err := canonicalPolicy(a)
	if err != nil {
		return false
	}
	cb, err := canonicalPolicy(b)
	return err == nil && bytes.Equal(ca, cb)
}

var setKeys = []string{"Action", "NotAction", "Resource", "NotResource"}

// actionAliases maps the name a store may keep an action under to the one the
// policy is written with, so a store that renames it is not seen as drifted.
var actionAliases = map[string]string{"s3:PutLifecycleConfiguration": "s3:PutBucketLifecycle"}

func canonicalPolicy(doc []byte) ([]byte, error) {
	var v map[string]any
	if err := json.Unmarshal(doc, &v); err != nil {
		return nil, err
	}
	if v == nil {
		return nil, fmt.Errorf("no policy document")
	}
	var stmts []any
	switch s := v["Statement"].(type) {
	case []any:
		stmts = s
	case map[string]any:
		stmts = []any{s}
	}
	canon := make([]string, 0, len(stmts))
	for _, s := range stmts {
		m, ok := s.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("a statement is not an object")
		}
		for _, k := range setKeys {
			if x, ok := m[k]; ok {
				set := stringSet(x)
				if k == "Action" || k == "NotAction" {
					set = aliased(set)
				}
				m[k] = set
			}
		}
		dropEmpty(m)
		out, err := json.Marshal(m) // map keys come out sorted
		if err != nil {
			return nil, err
		}
		canon = append(canon, string(out))
	}
	slices.Sort(canon)
	v["Statement"] = canon
	dropEmpty(v)
	return json.Marshal(v)
}

func aliased(set []string) []string {
	out := make([]string, len(set))
	for i, a := range set {
		if to, ok := actionAliases[a]; ok {
			a = to
		}
		out[i] = a
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func stringSet(x any) []string {
	var out []string
	switch s := x.(type) {
	case string:
		out = []string{s}
	case []any:
		for _, e := range s {
			out = append(out, fmt.Sprint(e))
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func dropEmpty(m map[string]any) {
	for k, x := range m {
		switch e := x.(type) {
		case nil:
			delete(m, k)
		case string:
			if e == "" {
				delete(m, k)
			}
		case []any:
			if len(e) == 0 {
				delete(m, k)
			}
		case []string:
			if len(e) == 0 {
				delete(m, k)
			}
		case map[string]any:
			if len(e) == 0 {
				delete(m, k)
			}
		}
	}
}
