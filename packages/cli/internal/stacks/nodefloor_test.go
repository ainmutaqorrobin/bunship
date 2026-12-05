package stacks_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/branding"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/config"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/stacks"
)

func TestMeetsMinVersion(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		current, min string
		want         bool
	}{
		// The bug a string compare would introduce: "9" > "22".
		{"numeric, not lexical (higher major)", "22.19.0", "9.0.0", true},
		{"numeric, not lexical (lower major)", "20.19.5", "22.19.0", false},
		{"an exact match satisfies the floor", "22.19.0", "22.19.0", true},
		{"minor is not ignored", "22.18.9", "22.19.0", false},
		{"patch is not ignored", "22.19.1", "22.19.0", true},
		{"missing segments count as zero (above)", "24", "22.19.0", true},
		{"missing segments count as zero (below)", "22", "22.19.0", false},
	}
	for _, tt := range tests {
		if got := stacks.MeetsMinVersion(tt.current, tt.min); got != tt.want {
			t.Errorf("%s: MeetsMinVersion(%q, %q) = %t, want %t", tt.name, tt.current, tt.min, got, tt.want)
		}
	}
}

func TestFloorFor(t *testing.T) {
	t.Parallel()
	cliFloor := stacks.NodeFloor{Min: stacks.CLIMinNode, Label: branding.Product, Source: "cli"}
	nuxtFloor := stacks.NodeFloor{Min: "22.22.3", Label: "Nuxt", Source: "stack"}
	tests := []struct {
		name   string
		stacks config.Stacks
		want   stacks.NodeFloor
	}{
		{"falls back to the CLI floor when no stack declares one", config.Stacks{API: config.Hono}, cliFloor},
		// Nest asks upstream for Node 20, but the skills CLI needs 22.20 regardless.
		{"a stack floor below the CLI floor never lowers it", config.Stacks{API: config.Nest}, cliFloor},
		{"reports the stack that raises the floor", config.Stacks{Web: config.Nuxt}, nuxtFloor},
		// Nest (20) is laxer than Nuxt (22.22.3), so the error must name Nuxt.
		{"takes the strictest floor across stacks", config.Stacks{Web: config.Nuxt, API: config.Nest}, nuxtFloor},
	}
	for _, tt := range tests {
		if got := stacks.FloorFor(config.Config{Stacks: tt.stacks}); got != tt.want {
			t.Errorf("%s: FloorFor(%+v) = %+v, want %+v", tt.name, tt.stacks, got, tt.want)
		}
	}
}

func TestNodeBoundStack(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		stacks config.Stacks
		want   string
	}{
		// Empty for stacks without a floor, so Bun-only machines are not refused.
		{"hono has no floor", config.Stacks{API: config.Hono}, ""},
		{"express has no floor", config.Stacks{API: config.Express}, ""},
		{"names a floored stack below the CLI floor", config.Stacks{API: config.Nest}, "NestJS"},
		{"names the floored stack among unfloored ones", config.Stacks{Web: config.Next, API: config.Hono}, "Next.js"},
		{"names the same stack the floor error would", config.Stacks{Web: config.Nuxt, API: config.Nest}, "Nuxt"},
	}
	for _, tt := range tests {
		if got := stacks.NodeBoundStack(config.Config{Stacks: tt.stacks}); got != tt.want {
			t.Errorf("%s: NodeBoundStack(%+v) = %q, want %q", tt.name, tt.stacks, got, tt.want)
		}
	}
}

// The engines field is what npm shows npx users; preflight enforces CLIMinNode. They
// must agree, or the warning and the hard failure disagree about what is supported.
func TestCLIMinNodeMatchesPackageEngines(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile(filepath.Join("..", "..", "package.json"))
	if err != nil {
		t.Fatalf("reading package.json: %v", err)
	}
	var pkg struct {
		Engines struct {
			Node string `json:"node"`
		} `json:"engines"`
	}
	if err := json.Unmarshal(raw, &pkg); err != nil {
		t.Fatalf("parsing package.json: %v", err)
	}
	if want := ">=" + stacks.CLIMinNode; pkg.Engines.Node != want {
		t.Errorf("package.json engines.node = %q, want %q", pkg.Engines.Node, want)
	}
}
