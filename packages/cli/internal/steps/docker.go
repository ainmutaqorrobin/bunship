package steps

import (
	"context"
	"strconv"
	"strings"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/config"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/jsonx"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/manifest"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/report"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/stacks"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/tmpl"
)

var dockerignore = []string{
	"**/node_modules",
	"**/.git",
	"**/.next",
	"**/.nuxt",
	"**/.output",
	"**/.expo",
	"**/dist",
	"**/coverage",
	".env",
	".env.*",
	"deploy/",
}

var loggingBlock = []string{
	"    logging:",
	"      driver: json-file",
	"      options: { max-size: '10m', max-file: '3' }",
}

// watchIgnore keeps build output and dependencies from being synced from the host into a
// dev container: they are platform-specific and the container builds its own.
var watchIgnore = []string{
	"node_modules/",
	"dist/",
	".next/",
	".nuxt/",
	".output/",
	".expo/",
	"coverage/",
}

// Docker writes a Dockerfile per containerized app, the prod and dev compose stacks, and
// the shared .dockerignore / .env.example.
var Docker = Step{
	ID:      "docker",
	Title:   "Generating Docker setup",
	Enabled: func(cfg config.Config) bool { return cfg.Docker },
	Run:     runDocker,
}

// dockerized returns the adapters that get a container, in generation order.
func dockerized(adapters []*stacks.Adapter) []*stacks.Adapter {
	var out []*stacks.Adapter
	for _, a := range adapters {
		if a.Docker != nil {
			out = append(out, a)
		}
	}
	return out
}

// apiOf returns the containerized api app, or nil.
func apiOf(containers []*stacks.Adapter) *stacks.Adapter {
	for _, a := range containers {
		if a.Kind == "api" {
			return a
		}
	}
	return nil
}

// healthcheck is the compose healthcheck block for an api container.
func healthcheck(spec *stacks.DockerSpec) []string {
	return []string{
		"    healthcheck:",
		"      test: ['CMD', 'wget', '-qO-', 'http://127.0.0.1:" + strconv.Itoa(spec.ContainerPort) + spec.HealthPath + "']",
		"      interval: 30s",
		"      timeout: 3s",
		"      retries: 3",
	}
}

func runDocker(_ context.Context, rc *RunContext, task report.Task) error {
	cfg := rc.Cfg
	all := stacks.Selected(cfg.Stacks)
	containers := dockerized(all)
	if len(containers) == 0 {
		rc.Report.Warn("Docker requested, but none of the selected stacks produce a container.")
		return nil
	}
	w := &rootWriter{root: cfg.TargetDir}

	// Every workspace member's package.json must be present in the image for
	// `bun install --frozen-lockfile` — including non-dockerized apps (e.g. Expo).
	copies := make([]string, len(all))
	for i, a := range all {
		copies[i] = "COPY apps/" + a.DirName + "/package.json apps/" + a.DirName + "/"
	}
	copyPkgJSONs := strings.Join(copies, "\n")

	task.Update("Dockerfiles")
	for _, a := range containers {
		spec := a.Docker
		vars := tmpl.Vars{
			"copyPkgJsons": copyPkgJSONs,
			"pkgName":      "@" + cfg.ProjectName + "/" + a.DirName,
			"appDir":       "apps/" + a.DirName,
		}
		for k, v := range spec.Vars {
			vars[k] = v
		}
		w.template("docker/"+spec.Template, "apps/"+a.DirName+"/Dockerfile", vars)
		if spec.Template == "vite-nginx.Dockerfile.tpl" {
			w.template("docker/nginx-spa.conf", "apps/"+a.DirName+"/nginx.conf", nil)
		}
	}

	task.Update("compose.yaml")
	api := apiOf(containers)
	lines := []string{"services:"}
	for _, a := range containers {
		spec := a.Docker
		lines = append(lines,
			"  "+a.DirName+":",
			"    build:",
			"      context: .",
			"      dockerfile: apps/"+a.DirName+"/Dockerfile",
			"    ports:",
			"      - '"+strconv.Itoa(spec.HostPort)+":"+strconv.Itoa(spec.ContainerPort)+"'",
			"    env_file:",
			"      - path: ./.env",
			"        required: false",
			"    restart: unless-stopped",
		)
		lines = append(lines, loggingBlock...)
		if a.Kind == "api" {
			lines = append(lines, healthcheck(spec)...)
		}
		if a.Kind == "web" && api != nil {
			lines = append(lines, "    depends_on:", "      - "+api.DirName)
		}
	}
	w.text("compose.yaml", strings.Join(lines, "\n"))

	// Dev stack: one image, one service per app, hot reload via `compose watch`.
	task.Update("compose.dev.yaml + dev.Dockerfile")
	w.template("docker/dev.Dockerfile.tpl", "dev.Dockerfile", tmpl.Vars{"copyPkgJsons": copyPkgJSONs})
	devLines := []string{
		"# Every app at once, with hot reload:",
		"#",
		"#   docker compose -f compose.dev.yaml up --watch",
		"#",
		"# --watch is what makes edits land in the running containers; plain `up` boots the",
		"# same stack but freezes the source at image-build time. There are no bind mounts:",
		"# Windows and macOS hosts do not deliver file events across one, which is where hot",
		"# reload quietly dies. Compose syncs the files in instead.",
		"services:",
	}
	for _, a := range containers {
		if a.DevPort == 0 {
			continue
		}
		spec := a.Docker
		port := strconv.Itoa(a.DevPort)
		env := jsonx.NewObject()
		if a.Kind == "api" {
			env.Set("PORT", port)
		}
		var args []string
		if spec.Dev != nil {
			for _, kv := range spec.Dev.Env {
				env.Set(kv.Key, kv.Value)
			}
			args = spec.Dev.Args
		}
		var command strings.Builder
		command.WriteString("    command: ['bun', 'run', 'dev'")
		for _, arg := range args {
			command.WriteString(", '" + arg + "'")
		}
		command.WriteString("]")
		devLines = append(devLines,
			"  "+a.DirName+":",
			"    build:",
			"      context: .",
			"      dockerfile: dev.Dockerfile",
			"    working_dir: /repo/apps/"+a.DirName,
			command.String(),
			"    ports:",
			"      - '"+port+":"+port+"'",
		)
		if env.Len() > 0 {
			devLines = append(devLines, "    environment:")
			for _, k := range env.Keys() {
				devLines = append(devLines, "      "+k+": '"+env.Str(k)+"'")
			}
		}
		devLines = append(devLines, "    env_file:", "      - path: ./.env", "        required: false")
		if a.Kind == "web" && api != nil {
			devLines = append(devLines, "    depends_on:", "      - "+api.DirName)
		}
		devLines = append(devLines,
			"    develop:",
			"      watch:",
			"        - action: sync",
			"          path: ./apps/"+a.DirName,
			"          target: /repo/apps/"+a.DirName,
			"          ignore:",
		)
		for _, p := range watchIgnore {
			devLines = append(devLines, "            - "+p)
		}
		devLines = append(devLines,
			// A new dependency cannot be synced in — node_modules only exists in the image.
			"        - action: rebuild",
			"          path: ./apps/"+a.DirName+"/package.json",
			"        - action: rebuild",
			"          path: ./bun.lock",
		)
	}
	w.text("compose.dev.yaml", strings.Join(devLines, "\n"))

	w.text(".dockerignore", strings.Join(dockerignore, "\n"))
	envExample := []string{
		"# Local runtime configuration for `docker compose up` (copy to .env).",
		"# App-level secrets belong here as well — .env is gitignored.",
	}
	if api != nil {
		envExample = append(envExample, "# PORT is baked into the images; override app config here instead.")
	}
	w.text(".env.example", strings.Join(envExample, "\n"))
	if w.err != nil {
		return w.err
	}

	services := make([]string, len(containers))
	for i, a := range containers {
		services[i] = a.DirName
	}
	rc.Docker = &manifest.Docker{
		Compose:    "compose.yaml",
		ComposeDev: "compose.dev.yaml",
		Services:   services,
	}
	return nil
}
