package skills_test

import (
	"regexp"
	"slices"
	"testing"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/config"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/skills"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/stacks"
)

// Agent Skills spec: 1-64 chars, lowercase alphanumerics and single hyphens, and the
// directory name must equal the SKILL.md name — so this is also what the CLI matches on.
var (
	skillNameRe    = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
	githubSourceRe = regexp.MustCompile(`^[\w.-]+/[\w.-]+$`)
)

func names(refs []stacks.SkillRef) []string {
	out := make([]string, len(refs))
	for i, r := range refs {
		out[i] = r.Name
	}
	return out
}

func TestEveryAdapterDeclaresWellFormedSkills(t *testing.T) {
	t.Parallel()
	slots := []struct {
		choices []config.StackID
		stacks  func(config.StackID) config.Stacks
	}{
		{config.WebChoices, func(id config.StackID) config.Stacks { return config.Stacks{Web: id} }},
		{config.MobileChoices, func(id config.StackID) config.Stacks { return config.Stacks{Mobile: id} }},
		{config.APIChoices, func(id config.StackID) config.Stacks { return config.Stacks{API: id} }},
	}
	for _, slot := range slots {
		for _, id := range slot.choices {
			adapters := stacks.Selected(slot.stacks(id))
			if len(adapters) != 1 {
				t.Errorf("stacks.Selected(%s) = %d adapters, want 1 (is it registered in all.go?)", id, len(adapters))
				continue
			}
			a := adapters[0]
			if len(a.Skills) == 0 {
				t.Errorf("adapter %s declares no skills, want at least one", id)
			}
			for _, s := range a.Skills {
				if !skillNameRe.MatchString(s.Name) || len(s.Name) > 64 {
					t.Errorf("adapter %s skill name %q is not a valid Agent Skills name", id, s.Name)
				}
				if !githubSourceRe.MatchString(s.Source) {
					t.Errorf("adapter %s skill %s source %q is not owner/repo", id, s.Name, s.Source)
				}
				if s.By == "" || s.About == "" {
					t.Errorf("adapter %s skill %s has By=%q About=%q, want both set", id, s.Name, s.By, s.About)
				}
			}
		}
	}
}

func TestExtraPacksCoverEveryNonStackID(t *testing.T) {
	t.Parallel()
	for _, id := range config.SkillPackIDs {
		if id == "stack" {
			continue
		}
		p, ok := skills.PackByID(id)
		if !ok || len(p.Skills) == 0 {
			t.Errorf("PackByID(%s) = %+v, %t, want a pack with skills", id, p, ok)
		}
	}
}

func TestPlannedHonoursPackSelection(t *testing.T) {
	t.Parallel()
	tests := []struct {
		packs []config.SkillPackID
		want  []string
	}{
		{packs: nil, want: nil},
		{packs: []config.SkillPackID{"web-design"}, want: []string{"web-design-guidelines"}},
		{
			packs: []config.SkillPackID{"stack", "frontend-design"},
			want:  []string{"vercel-react-best-practices", "frontend-design"},
		},
	}
	for _, tt := range tests {
		cfg := config.Config{Stacks: config.Stacks{Web: config.Next}, Skills: tt.packs}
		if got := names(skills.Planned(cfg)); !slices.Equal(got, tt.want) {
			t.Errorf("Planned(next, %v) = %v, want %v", tt.packs, got, tt.want)
		}
	}
}

func TestPlannedNeverListsANameTwice(t *testing.T) {
	t.Parallel()
	for _, web := range config.WebChoices {
		for _, api := range config.APIChoices {
			cfg := config.Config{
				Stacks: config.Stacks{Web: web, Mobile: config.Expo, API: api},
				Skills: config.SkillPackIDs,
			}
			got := names(skills.Planned(cfg))
			seen := map[string]bool{}
			for _, n := range got {
				if seen[n] {
					t.Errorf("Planned(%s+expo+%s, all packs) lists %s twice: %v", web, api, n, got)
				}
				seen[n] = true
			}
		}
	}
}

func TestGroupBySourceYieldsOneClonePerRepoInOrder(t *testing.T) {
	t.Parallel()
	groups := skills.GroupBySource(skills.Planned(config.Config{
		Stacks: config.Stacks{Web: config.ReactVite, API: config.Fastify},
		Skills: []config.SkillPackID{"stack", "web-design"},
	}))
	var sources []string
	for _, g := range groups {
		sources = append(sources, g.Source)
	}
	if want := []string{"vercel-labs/agent-skills", "mcollina/skills"}; !slices.Equal(sources, want) {
		t.Fatalf("GroupBySource() sources = %v, want %v", sources, want)
	}
	want := []string{"vercel-react-best-practices", "vercel-composition-patterns", "web-design-guidelines"}
	if got := names(groups[0].Refs); !slices.Equal(got, want) {
		t.Errorf("GroupBySource() vercel-labs group = %v, want %v", got, want)
	}
}

func TestDirs(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		agents []config.AgentID
		want   []string
	}{
		{"claude has its own dir", []config.AgentID{"claude"}, []string{".claude/skills"}},
		{
			"universal agents share .agents",
			[]config.AgentID{"cursor", "codex", "copilot", "gemini"},
			[]string{".agents/skills"},
		},
		{"all agents, sorted and distinct", config.AgentIDs, []string{".agents/skills", ".claude/skills", ".windsurf/skills"}},
	}
	for _, tt := range tests {
		if got := skills.Dirs(tt.agents); !slices.Equal(got, tt.want) {
			t.Errorf("%s: Dirs(%v) = %v, want %v", tt.name, tt.agents, got, tt.want)
		}
	}
}

func TestCLIAgentKeysCoverEveryAgent(t *testing.T) {
	t.Parallel()
	for i, key := range skills.CLIAgentKeys(config.AgentIDs) {
		if key == "" {
			t.Errorf("CLIAgentKeys(%s) = \"\", want the skills CLI's -a name", config.AgentIDs[i])
		}
	}
}
