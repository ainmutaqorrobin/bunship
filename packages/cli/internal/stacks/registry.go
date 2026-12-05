package stacks

import (
	"strconv"
	"strings"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/branding"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/config"
)

// CLIMinNode is the generator's own Node floor. The skills CLI declares >=22.20.0 and
// runs under the node on PATH, and Node 20 left upstream support in April 2026.
// Enforced in preflight rather than left to `engines`, because npx only warns on it.
const CLIMinNode = "22.20.0"

// Get returns the adapter for id.
func Get(id config.StackID) (*Adapter, bool) {
	for _, a := range all {
		if a.ID == id {
			return a, true
		}
	}
	return nil, false
}

// Selected returns the selected adapters in generation order: web → mobile → api.
// Unknown ids are skipped; config validation only ever produces known ones.
func Selected(s config.Stacks) []*Adapter {
	var out []*Adapter
	for _, id := range []config.StackID{s.Web, s.Mobile, s.API} {
		if id == "" {
			continue
		}
		if a, ok := Get(id); ok {
			out = append(out, a)
		}
	}
	return out
}

// CompareVersions compares dotted versions numerically; missing segments count as 0.
func CompareVersions(a, b string) int {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < max(len(pa), len(pb)); i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

// MeetsMinVersion reports whether current is at least min.
func MeetsMinVersion(current, min string) bool { return CompareVersions(current, min) >= 0 }

// NodeFloor is the strictest Node floor for a run and who demands it.
type NodeFloor struct {
	Min   string
	Label string
	// Source is "cli" or "stack" (a selected framework needs more than the CLI's floor).
	Source string
}

// FloorFor returns the CLI's own floor, raised by any selected stack that demands more.
// A stack floor below CLIMinNode never lowers it.
func FloorFor(cfg config.Config) NodeFloor {
	f := NodeFloor{Min: CLIMinNode, Label: branding.Product, Source: "cli"}
	for _, a := range Selected(cfg.Stacks) {
		if a.MinNode != "" && CompareVersions(a.MinNode, f.Min) > 0 {
			f = NodeFloor{Min: a.MinNode, Label: a.Label, Source: "stack"}
		}
	}
	return f
}

// NodeBoundStack returns the label of a selected stack whose framework CLI needs a real
// node on PATH, or "". Prefers the stack that set the floor, so both errors name the same
// culprit.
func NodeBoundStack(cfg config.Config) string {
	f := FloorFor(cfg)
	if f.Source == "stack" {
		return f.Label
	}
	for _, a := range Selected(cfg.Stacks) {
		if a.MinNode != "" {
			return a.Label
		}
	}
	return ""
}
