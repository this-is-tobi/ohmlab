package agents

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strings"

	"gopkg.in/yaml.v3"
)

// hubObjects names the agent chart's VaultConnection and VaultAuth.
const hubObjects = "argocd-agent-hub"

// Settings are what the agent's chart renders with the instance's values, so
// that nothing here has to compute it a second time.
type Settings struct {
	Cluster                 string
	Principal               string // host:port
	Vault                   string // the address of the hub's, from the cluster
	AuthMount, AuthRole     string
	Audience                string
	ServiceAccount          string // the one Vault knows
	Mount                   string // the PKI engine, whose role is the cluster's name
	AgentImage, ArgoCDImage string
}

// manifest is the part of an object ReadSettings looks at.
type manifest struct {
	Kind     string `yaml:"kind"`
	Metadata struct {
		Name   string            `yaml:"name"`
		Labels map[string]string `yaml:"labels"`
	} `yaml:"metadata"`
	Spec struct {
		Address string `yaml:"address"`
		Mount   string `yaml:"mount"`
		JWT     struct {
			Role           string   `yaml:"role"`
			ServiceAccount string   `yaml:"serviceAccount"`
			Audiences      []string `yaml:"audiences"`
		} `yaml:"jwt"`
		Template struct {
			Spec struct {
				Containers []struct {
					Image string `yaml:"image"`
					Env   []struct {
						Name  string `yaml:"name"`
						Value string `yaml:"value"`
					} `yaml:"env"`
				} `yaml:"containers"`
			} `yaml:"spec"`
		} `yaml:"template"`
	} `yaml:"spec"`
}

// ReadSettings reads a render of the agent's chart.
func ReadSettings(render []byte) (Settings, error) {
	var s Settings
	dec := yaml.NewDecoder(bytes.NewReader(render))
	for {
		var m manifest
		err := dec.Decode(&m)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			// yaml quotes what it could not read, which may be a value.
			return Settings{}, errors.New("the agent's chart renders something that is not YAML")
		}
		switch containers := m.Spec.Template.Spec.Containers; m.Kind + "/" + m.Metadata.Name {
		case "Deployment/" + agentWorkload:
			s.Cluster = m.Metadata.Labels[agentName]
			if len(containers) == 0 {
				continue
			}
			s.AgentImage = containers[0].Image
			env := map[string]string{}
			for _, e := range containers[0].Env {
				env[e.Name] = e.Value
			}
			s.Principal = net.JoinHostPort(env["ARGOCD_AGENT_REMOTE_SERVER"], env["ARGOCD_AGENT_REMOTE_PORT"])
		case "StatefulSet/argocd-application-controller":
			if len(containers) > 0 {
				s.ArgoCDImage = containers[0].Image
			}
		case "VaultConnection/" + hubObjects:
			s.Vault = m.Spec.Address
		case "VaultAuth/" + hubObjects:
			s.AuthMount, s.AuthRole, s.ServiceAccount = m.Spec.Mount, m.Spec.JWT.Role, m.Spec.JWT.ServiceAccount
			if len(m.Spec.JWT.Audiences) > 0 {
				s.Audience = m.Spec.JWT.Audiences[0]
			}
		case "VaultPKISecret/" + ClientSecret:
			s.Mount = m.Spec.Mount
		}
	}
	switch {
	case s.Cluster == "" || s.AgentImage == "" || s.ArgoCDImage == "":
		return Settings{}, errors.New("the chart renders no agent: is it the argocd-agent app's?")
	case s.Vault == "" || s.AuthMount == "" || s.Mount == "":
		return Settings{}, errors.New("nothing would renew the agent's certificate: set certificates.enabled in its values")
	}
	return s, nil
}

// hostPort is the address behind a URL.
func hostPort(address string) (string, error) {
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" {
		return "", fmt.Errorf("%q is not a URL", address)
	}
	return net.JoinHostPort(u.Hostname(), cmp.Or(u.Port(), map[string]string{"https": "443", "http": "80"}[u.Scheme])), nil
}

// imageTag is what follows an image's name, its digest left out.
func imageTag(image string) string {
	image, _, _ = strings.Cut(image, "@")
	_, tag, _ := strings.Cut(image[strings.LastIndex(image, "/")+1:], ":")
	return tag
}
