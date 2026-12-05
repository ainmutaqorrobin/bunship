package steps

import (
	"context"
	"strconv"
	"strings"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/config"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/manifest"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/report"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/stacks"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/tmpl"
)

var requiredSecrets = []string{"VPS_SSH_PRIVATE_KEY", "VPS_HOST", "VPS_USER", "VPS_APP_DIR"}

const ciSetup = `      - uses: actions/checkout@v4
      - uses: oven-sh/setup-bun@v2
        with:
          bun-version: 1.3.x
      - run: bun install --frozen-lockfile`

func ciYml(services []string) string {
	yml := `name: CI

on:
  push:
    branches: [main]
  pull_request:

jobs:
  quality:
    runs-on: ubuntu-latest
    steps:
` + ciSetup + `
      - run: bun run lint
      - run: bun run format:check
      - run: bun run typecheck
      - run: bun run knip

  build:
    runs-on: ubuntu-latest
    steps:
` + ciSetup + `
      - run: bun run build`
	if len(services) == 0 {
		return yml
	}
	return yml + `

  docker:
    runs-on: ubuntu-latest
    strategy:
      matrix:
        app: [` + strings.Join(services, ", ") + `]
    steps:
      - uses: actions/checkout@v4
      - uses: docker/setup-buildx-action@v3
      # Validates every Dockerfile on PR without pushing anything.
      - uses: docker/build-push-action@v6
        with:
          context: .
          file: apps/${{ matrix.app }}/Dockerfile
          push: false
          cache-from: type=gha
          cache-to: type=gha,mode=max`
}

func deployYml(services []string) string {
	return `name: Deploy

on:
  push:
    branches: [main]
    paths: ['apps/**', 'deploy/**', 'compose.yaml', '.github/workflows/deploy.yml']
  workflow_dispatch:
    inputs:
      environment:
        description: Target environment
        type: choice
        options: [staging, production]
        default: staging

concurrency:
  group: deploy-${{ inputs.environment || 'staging' }}
  cancel-in-progress: false

permissions:
  contents: read
  packages: write

jobs:
  build-push:
    runs-on: ubuntu-latest
    strategy:
      matrix:
        app: [` + strings.Join(services, ", ") + `]
    steps:
      - uses: actions/checkout@v4
      - uses: docker/setup-buildx-action@v3
      - uses: docker/login-action@v3
        with:
          registry: ghcr.io
          username: ${{ github.actor }}
          password: ${{ secrets.GITHUB_TOKEN }}
      - id: meta
        uses: docker/metadata-action@v5
        with:
          images: ghcr.io/${{ github.repository }}/${{ matrix.app }}
          # A moving tag for compose to reference + an immutable sha tag for rollback.
          tags: |
            type=raw,value=${{ inputs.environment || 'staging' }}
            type=sha
      - uses: docker/build-push-action@v6
        with:
          context: .
          file: apps/${{ matrix.app }}/Dockerfile
          # The VPS is x86 — an ARM-built image fails there with "exec format error".
          platforms: linux/amd64
          push: true
          tags: ${{ steps.meta.outputs.tags }}
          labels: ${{ steps.meta.outputs.labels }}
          cache-from: type=gha
          cache-to: type=gha,mode=max

  deploy:
    needs: build-push
    runs-on: ubuntu-latest
    # The production environment should have a required reviewer configured on GitHub.
    environment: ${{ inputs.environment || 'staging' }}
    steps:
      - uses: webfactory/ssh-agent@v0.9.0
        with:
          ssh-private-key: ${{ secrets.VPS_SSH_PRIVATE_KEY }}
      - name: Deploy over SSH
        run: |
          ssh -o StrictHostKeyChecking=accept-new -p ${{ secrets.VPS_PORT || 22 }} \
            ${{ secrets.VPS_USER }}@${{ secrets.VPS_HOST }} << 'DEPLOY'
          set -e
          cd "${{ secrets.VPS_APP_DIR }}"
          echo "${{ secrets.GITHUB_TOKEN }}" | docker login ghcr.io -u "${{ github.actor }}" --password-stdin
          docker compose pull
          docker compose up -d --remove-orphans
          # When a database lands: docker compose exec -T api <migrate command>
          docker image prune -f
          DEPLOY`
}

// CICD writes the GitHub Actions workflows and, when any app is containerized, the
// VPS-side deploy bundle.
var CICD = Step{
	ID:      "cicd",
	Title:   "Generating CI/CD workflows",
	Enabled: func(cfg config.Config) bool { return cfg.CICD },
	Run:     runCICD,
}

func runCICD(_ context.Context, rc *RunContext, task report.Task) error {
	cfg := rc.Cfg
	containers := dockerized(stacks.Selected(cfg.Stacks))
	services := make([]string, len(containers))
	for i, a := range containers {
		services[i] = a.DirName
	}
	w := &rootWriter{root: cfg.TargetDir}

	task.Update("ci.yml + deploy.yml")
	w.text(".github/workflows/ci.yml", ciYml(services))
	if len(services) == 0 {
		if w.err != nil {
			return w.err
		}
		rc.Report.Warn("CI generated; deploy workflow skipped (no containerized apps).")
		rc.CICD = &manifest.CICD{
			Workflows:       []string{".github/workflows/ci.yml"},
			RequiredSecrets: []string{},
			Environments:    []string{},
		}
		return nil
	}
	w.text(".github/workflows/deploy.yml", deployYml(services))

	// The VPS-side bundle: image-based compose, nginx configs, env seed, bootstrap doc.
	task.Update("deploy/ bundle")
	lines := []string{
		"# Lives on the VPS as docker-compose.yml — CI pulls, never builds.",
		"services:",
	}
	api := apiOf(containers)
	for _, a := range containers {
		spec := a.Docker
		lines = append(lines,
			"  "+a.DirName+":",
			"    image: ${"+strings.ToUpper(a.DirName)+"_IMAGE}",
			"    ports:",
			// 127.0.0.1 on purpose: Docker's iptables bypass UFW; nginx is the only ingress.
			"      - '127.0.0.1:"+strconv.Itoa(spec.HostPort)+":"+strconv.Itoa(spec.ContainerPort)+"'",
			"    env_file:",
			"      - path: ./env/"+a.DirName+".env",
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
	w.text("deploy/docker-compose.vps.yml", strings.Join(lines, "\n"))

	envLines := []string{
		"# Copy to /srv/<app>/.env on the VPS. Compose substitution vars ONLY — no app secrets.",
	}
	for _, a := range containers {
		envLines = append(envLines, strings.ToUpper(a.DirName)+"_IMAGE=ghcr.io/OWNER/REPO/"+a.DirName+":staging")
	}
	w.text("deploy/env.example", strings.Join(envLines, "\n"))

	for _, a := range containers {
		src := "deploy/nginx-web.conf"
		if a.Kind == "api" {
			src = "deploy/nginx-api.conf"
		}
		w.template(src, "deploy/nginx/"+a.DirName+".conf", nil)
	}
	w.template("deploy/README.md.tpl", "deploy/README.md", tmpl.Vars{"projectName": cfg.ProjectName})
	if w.err != nil {
		return w.err
	}

	rc.CICD = &manifest.CICD{
		Workflows:       []string{".github/workflows/ci.yml", ".github/workflows/deploy.yml"},
		RequiredSecrets: append([]string(nil), requiredSecrets...),
		Environments:    []string{"staging", "production"},
	}
	return nil
}
