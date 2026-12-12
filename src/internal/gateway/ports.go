package gateway

import (
	"fmt"
	"regexp"
	"sort"

	"github.com/margo-demo/margo/pkg/margo"
)

// Host-port conflict detection (WFM value-add, not defined by Margo).
//
// Two compose deployments on the same device that publish the same host port
// cannot both run: the device runtime refuses the second one and flightctl
// rolls back the whole device update, which then also blocks every later
// change to that device. The WFM knows every deployment it has sent to a
// client, so it checks port-like parameters before publishing.

var rePort = regexp.MustCompile(`(?i)port`)

// PortConflict describes one host port that is already used on the device.
type PortConflict struct {
	Parameter    string `json:"parameter"`
	Port         int    `json:"port"`
	DeploymentID string `json:"deploymentId"`
	Deployment   string `json:"deployment"`
	Suggested    int    `json:"suggested,omitempty"`
}

func toInt(v interface{}) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		if n == float64(int(n)) {
			return int(n), true
		}
	case uint64:
		return int(n), true
	}
	return 0, false
}

// docPorts returns host port -> parameter name for the port-like parameters
// of doc that apply to components of its deployment profile.
func docPorts(doc *margo.ApplicationDeployment) map[int]string {
	out := map[int]string{}
	if doc == nil {
		return out
	}
	comps := map[string]bool{}
	for _, c := range doc.Spec.DeploymentProfile.Components {
		comps[c.Name] = true
	}
	for name, p := range doc.Spec.Parameters {
		port, ok := toInt(p.Value)
		if !ok || port <= 0 {
			continue
		}
		applies := false
		for _, t := range p.Targets {
			if !rePort.MatchString(name) && !rePort.MatchString(t.Pointer) {
				continue
			}
			for _, c := range t.Components {
				if comps[c] {
					applies = true
				}
			}
		}
		if applies {
			out[port] = name
		}
	}
	return out
}

// portConflictsLocked compares doc with the other active deployments of the
// same WFM client (the same host). Store lock must be held.
func (g *Gateway) portConflictsLocked(doc *margo.ApplicationDeployment, clientID, excludeID string) []PortConflict {
	mine := docPorts(doc)
	if len(mine) == 0 {
		return nil
	}
	used := map[int]*DeploymentRecord{}
	for _, d := range g.Store.S.Deployments {
		if d.Phase != "active" || d.ClientID != clientID || d.ID == excludeID {
			continue
		}
		for port := range docPorts(d.Doc) {
			used[port] = d
		}
	}
	var out []PortConflict
	taken := map[int]bool{}
	for p := range used {
		taken[p] = true
	}
	for p := range mine {
		taken[p] = true
	}
	ports := make([]int, 0, len(mine))
	for p := range mine {
		ports = append(ports, p)
	}
	sort.Ints(ports)
	for _, port := range ports {
		d, clash := used[port]
		if !clash {
			continue
		}
		s := port + 1
		for taken[s] {
			s++
		}
		taken[s] = true
		out = append(out, PortConflict{Parameter: mine[port], Port: port, DeploymentID: d.ID, Deployment: d.Doc.Metadata.Name, Suggested: s})
	}
	return out
}

func conflictFields(cs []PortConflict) margo.FieldErrors {
	var f margo.FieldErrors
	for _, c := range cs {
		f = append(f, margo.FieldError{Field: c.Parameter,
			Message: fmt.Sprintf("host port %d is already used on this device by %s; try %d", c.Port, c.Deployment, c.Suggested)})
	}
	return f
}
