package manifest_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/config"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/jsonx"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/manifest"
)

var cfg = config.Config{
	ProjectName: "demo",
	TargetDir:   "C:/x/demo",
	Stacks:      config.Stacks{Web: config.Next, API: config.Nest},
	Docker:      true,
	Agents:      []config.AgentID{"claude"},
	Skills:      []config.SkillPackID{"stack"},
	Git:         true,
	Output:      "json",
}

func bareParts(linker string) manifest.Parts {
	return manifest.Parts{BunLinker: linker, Git: manifest.Git{}}
}

// topLevelKeys returns the manifest's keys as they are serialized.
func topLevelKeys(t *testing.T, m *manifest.Manifest) []string {
	t.Helper()
	o, err := jsonx.ParseObject([]byte(jsonx.MustStringify(m)))
	if err != nil {
		t.Fatalf("manifest does not round-trip through JSON: %v", err)
	}
	return o.Keys()
}

func TestBuildCarriesAgentRelevantFacts(t *testing.T) {
	t.Parallel()
	scripts := &manifest.OrderedStrings{}
	scripts.Set("dev", "bun --filter '*' dev")
	m := manifest.Build(cfg, "0.1.0", manifest.Parts{
		Scripts:   scripts,
		BunLinker: "hoisted",
		Docker:    &manifest.Docker{Compose: "compose.yaml", ComposeDev: "compose.dev.yaml", Services: []string{"web", "api"}},
		AgentHooks: &manifest.AgentHooks{
			Agents: []config.AgentID{"claude"}, Script: "scripts/agent-format.ts",
			Files: []string{".claude/settings.json"},
		},
		AgentSkills: &manifest.AgentSkills{
			Packs:     []config.SkillPackID{"stack"},
			Installed: []manifest.Skill{{Name: "vercel-react-best-practices", Source: "vercel-labs/agent-skills"}},
			Failed: []manifest.FailedSkill{
				{Name: "nestjs-best-practices", Source: "kadajett/agent-nestjs-skills", Reason: "offline"},
			},
			Dirs: []string{".claude/skills"},
			Lock: "skills-lock.json",
		},
		Git: manifest.Git{Initialized: true, Committed: true},
	}, true, nil)

	if !m.OK {
		t.Errorf("Build().OK = false, want true")
	}
	if m.Tooling.BunLinker != "hoisted" {
		t.Errorf("Build().Tooling.BunLinker = %q, want %q", m.Tooling.BunLinker, "hoisted")
	}
	if got, want := m.Docker.Services, []string{"web", "api"}; !slices.Equal(got, want) {
		t.Errorf("Build().Docker.Services = %v, want %v", got, want)
	}
	if got, want := m.AgentHooks.Files, []string{".claude/settings.json"}; !slices.Equal(got, want) {
		t.Errorf("Build().AgentHooks.Files = %v, want %v", got, want)
	}
	// A failed skill is data for the agent, not a failed run.
	if got := m.AgentSkills.Failed[0].Name; got != "nestjs-best-practices" {
		t.Errorf("Build().AgentSkills.Failed[0].Name = %q, want %q", got, "nestjs-best-practices")
	}
	// Install off: the manifest must tell the agent to install.
	if !slices.ContainsFunc(m.NextSteps, func(s string) bool { return strings.HasPrefix(s, "bun install") }) {
		t.Errorf("Build(install=false).NextSteps = %q, want a `bun install` step", m.NextSteps)
	}
	if m.Error != nil {
		t.Errorf("Build(ok).Error = %+v, want nil", m.Error)
	}
}

func TestBuildTimings(t *testing.T) {
	t.Parallel()
	without := manifest.Build(cfg, "0.1.0", bareParts("isolated"), true, nil)
	if without.Timings != nil {
		t.Errorf("Build(no timings).Timings = %+v, want nil", without.Timings)
	}
	if keys := topLevelKeys(t, without); slices.Contains(keys, "timings") {
		t.Errorf("Build(no timings) serializes keys %v, want no \"timings\"", keys)
	}

	timings := &manifest.Timings{
		TotalMS: 1200,
		Steps:   []manifest.StepTiming{{ID: "scaffold-apps", MS: 900}},
		Apps:    []manifest.AppTiming{{Stack: config.Next, MS: 850}},
	}
	parts := bareParts("isolated")
	parts.Timings = timings
	m := manifest.Build(cfg, "0.1.0", parts, true, nil)
	if !reflect.DeepEqual(m.Timings, timings) {
		t.Errorf("Build().Timings = %+v, want %+v", m.Timings, timings)
	}
	// Additive field: it sits after nextSteps so existing consumers see the same shape.
	keys := topLevelKeys(t, m)
	if got, want := keys[len(keys)-2:], []string{"nextSteps", "timings"}; !slices.Equal(got, want) {
		t.Errorf("Build() last keys = %v, want %v", got, want)
	}
}

func TestBuildFailureCarriesErrorBlock(t *testing.T) {
	t.Parallel()
	m := manifest.Build(cfg, "0.1.0", bareParts("hoisted"), false,
		&manifest.Error{Step: "scaffold-apps", Message: "boom", Tail: []string{"line"}})
	if m.OK {
		t.Errorf("Build(failed).OK = true, want false")
	}
	if m.Error == nil || m.Error.Step != "scaffold-apps" {
		t.Fatalf("Build(failed).Error = %+v, want step scaffold-apps", m.Error)
	}
	// An absent hint is omitted, not serialized as "".
	o, err := jsonx.ParseObject([]byte(jsonx.MustStringify(m)))
	if err != nil {
		t.Fatalf("manifest does not round-trip through JSON: %v", err)
	}
	if got, want := o.Obj("error").Keys(), []string{"step", "message", "tail"}; !slices.Equal(got, want) {
		t.Errorf("Build(failed) error keys = %v, want %v", got, want)
	}
}

func TestBuildEmptyCollectionsSerializeAsEmpty(t *testing.T) {
	t.Parallel()
	got := jsonx.MustStringify(manifest.Build(cfg, "0.1.0", bareParts("isolated"), true, nil))
	for _, want := range []string{`"apps": []`, `"scripts": {}`, `"docker": null`, `"cicd": null`} {
		if !strings.Contains(got, want) {
			t.Errorf("Build() JSON lacks %s:\n%s", want, got)
		}
	}
}
