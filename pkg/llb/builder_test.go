package llb

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/moby/buildkit/client/llb"
	"github.com/moby/buildkit/solver/pb"
	ocispecs "github.com/opencontainers/image-spec/specs-go/v1"
	"gitlab.com/cmdjulian/mopy/pkg/config"
)

func decodeOps(t *testing.T, state llb.State) []*pb.Op {
	t.Helper()
	def, err := state.Marshal(context.Background())
	if err != nil {
		t.Fatalf("state.Marshal failed: %v", err)
	}
	ops := make([]*pb.Op, 0, len(def.Def))
	for _, dt := range def.Def {
		var op pb.Op
		if err := op.UnmarshalVT(dt); err != nil {
			t.Fatalf("op.UnmarshalVT failed: %v", err)
		}
		ops = append(ops, &op)
	}
	return ops
}

func sourceIdentifiers(ops []*pb.Op) []string {
	var ids []string
	for _, op := range ops {
		if src := op.GetSource(); src != nil {
			ids = append(ids, src.Identifier)
		}
	}
	return ids
}

func execOps(ops []*pb.Op) []*pb.ExecOp {
	var out []*pb.ExecOp
	for _, op := range ops {
		if ex := op.GetExec(); ex != nil {
			out = append(out, ex)
		}
	}
	return out
}

func containsSubstr(items []string, substr string) bool {
	for _, item := range items {
		if strings.Contains(item, substr) {
			return true
		}
	}
	return false
}

func TestBuildLLBErrors(t *testing.T) {
	if _, err := BuildLLB(nil, BuildOptions{}); err == nil {
		t.Fatal("expected error for nil config")
	}

	cfg := &config.Config{
		PythonVersion: "3.12",
		Flavour:       "gentoo",
	}
	if _, err := BuildLLB(cfg, BuildOptions{}); err == nil {
		t.Fatal("expected error for unsupported flavour")
	}
}

func TestBuildLLBV1DistrolessAndFallback(t *testing.T) {
	cfg, err := config.NewFromBytes([]byte(`
apiVersion: v1
python: "3.9"
pip:
  - requests
  - ./requirements.txt
  - ./my-pkg
project: ./main.py
envs:
  APP_ENV: prod
labels:
  org.example.python: "${mopy.python.version}"
`))
	if err != nil {
		t.Fatalf("NewFromBytes: %v", err)
	}

	amd64 := ocispecs.Platform{OS: "linux", Architecture: "amd64"}
	out, err := BuildLLB(cfg, BuildOptions{TargetPlatform: &amd64})
	if err != nil {
		t.Fatalf("BuildLLB amd64: %v", err)
	}

	ops := decodeOps(t, out.State)
	srcs := sourceIdentifiers(ops)
	if !containsSubstr(srcs, "gcr.io/distroless/python3:nonroot@sha256:") {
		t.Errorf("expected distroless 3.9 image on amd64, got sources: %v", srcs)
	}
	if !containsSubstr(srcs, "docker-image://docker.io/library/python:3.9") {
		t.Errorf("expected python:3.9 builder image, got sources: %v", srcs)
	}

	// Verify readonly bind mount for requirements.txt and pip cache mount.
	var sawReadonlyReq, sawPipCache bool
	for _, ex := range execOps(ops) {
		for _, m := range ex.Mounts {
			if m.MountType == pb.MountType_BIND && m.Readonly && strings.HasSuffix(m.Selector, "requirements.txt") {
				sawReadonlyReq = true
			}
			if m.MountType == pb.MountType_CACHE && m.CacheOpt != nil && m.CacheOpt.ID == "pip-cache" {
				sawPipCache = true
			}
		}
	}
	if !sawReadonlyReq {
		t.Error("expected readonly bind mount for requirements.txt")
	}
	if !sawPipCache {
		t.Error("expected persistent pip-cache mount")
	}

	// Verify ImageConfig fields.
	if out.ImageConfig.OS != "linux" || out.ImageConfig.Architecture != "amd64" {
		t.Errorf("unexpected platform: %+v", out.ImageConfig.Platform)
	}
	if out.ImageConfig.Config.User != "65532:65532" {
		t.Errorf("unexpected user: %q", out.ImageConfig.Config.User)
	}
	if out.ImageConfig.Config.WorkingDir != "/home/nonroot" {
		t.Errorf("unexpected workdir: %q", out.ImageConfig.Config.WorkingDir)
	}
	if len(out.ImageConfig.Config.Entrypoint) != 1 || out.ImageConfig.Config.Entrypoint[0] != "python" {
		t.Errorf("unexpected entrypoint: %v", out.ImageConfig.Config.Entrypoint)
	}
	if len(out.ImageConfig.Config.Cmd) != 1 || out.ImageConfig.Config.Cmd[0] != "/home/nonroot/main.py" {
		t.Errorf("unexpected cmd: %v", out.ImageConfig.Config.Cmd)
	}
	if out.ImageConfig.Config.Labels["org.example.python"] != "3.9" {
		t.Errorf("expected placeholder expansion to 3.9, got %q", out.ImageConfig.Config.Labels["org.example.python"])
	}
	var sbom []string
	if err := json.Unmarshal([]byte(out.ImageConfig.Config.Labels["mopy.sbom"]), &sbom); err != nil {
		t.Fatalf("unmarshal mopy.sbom: %v", err)
	}
	if len(sbom) != 3 {
		t.Errorf("expected 3 sbom entries, got %v", sbom)
	}

	// Verify non-amd64/arm64 falls back to python:3.9-slim instead of distroless.
	s390x := ocispecs.Platform{OS: "linux", Architecture: "s390x"}
	outFallback, err := BuildLLB(cfg, BuildOptions{TargetPlatform: &s390x})
	if err != nil {
		t.Fatalf("BuildLLB s390x: %v", err)
	}
	fallbackSrcs := sourceIdentifiers(decodeOps(t, outFallback.State))
	if !containsSubstr(fallbackSrcs, "python:3.9-slim") {
		t.Errorf("expected python:3.9-slim fallback on s390x, got %v", fallbackSrcs)
	}
}

func TestBuildLLBAllFlavours(t *testing.T) {
	flavours := []struct {
		flavour        string
		expectedSrc    string
		expectedPkgCmd string
		expectedCache  string
	}{
		{"debian", "python:3.12", "apt-get install", "apt-cache"},
		{"slim", "python:3.12-slim", "apt-get install", "apt-cache"},
		{"ubuntu", "ubuntu:24.04", "apt-get install", "apt-cache"},
		{"alpine", "python:3.12-alpine", "apk add", "apk-cache"},
	}

	armV7 := ocispecs.Platform{OS: "linux", Architecture: "arm", Variant: "v7"}
	for _, tc := range flavours {
		t.Run(tc.flavour, func(t *testing.T) {
			cfg, err := config.NewFromBytes([]byte(`
apiVersion: v2
python: "3.12"
flavour: ` + tc.flavour + `
runtime-deps:
  - curl
pip:
  - flask
`))
			if err != nil {
				t.Fatalf("NewFromBytes: %v", err)
			}

			out, err := BuildLLB(cfg, BuildOptions{TargetPlatform: &armV7})
			if err != nil {
				t.Fatalf("BuildLLB: %v", err)
			}

			ops := decodeOps(t, out.State)
			srcs := sourceIdentifiers(ops)
			if !containsSubstr(srcs, tc.expectedSrc) {
				t.Errorf("expected source %q in %v", tc.expectedSrc, srcs)
			}

			var sawPkgCmd, sawCache bool
			for _, ex := range execOps(ops) {
				joined := strings.Join(ex.Meta.Args, " ")
				if strings.Contains(joined, tc.expectedPkgCmd) && strings.Contains(joined, "curl") {
					sawPkgCmd = true
				}
				for _, m := range ex.Mounts {
					if m.MountType == pb.MountType_CACHE && m.CacheOpt != nil && m.CacheOpt.ID == tc.expectedCache {
						sawCache = true
					}
				}
			}
			if !sawPkgCmd {
				t.Errorf("expected %q with runtime-dep curl", tc.expectedPkgCmd)
			}
			if !sawCache {
				t.Errorf("expected cache mount %q", tc.expectedCache)
			}
			if out.ImageConfig.Architecture != "arm" || out.ImageConfig.Variant != "v7" {
				t.Errorf("unexpected platform: %+v", out.ImageConfig.Platform)
			}
		})
	}
}

func TestBuildLLBUVSecretsSSHAndV2Config(t *testing.T) {
	cfg, err := config.NewFromBytes([]byte(`
apiVersion: v2
python: "3.12"
flavour: slim
package-manager: uv
user: "1000:1000"
workdir: /app
entrypoint: ["uvicorn"]
cmd: ["app:main", "--host", "0.0.0.0"]
ports:
  - "8000"
  - "9090/udp"
secrets:
  - id: npmrc
    target: /root/.npmrc
  - id: api_token
    env: API_TOKEN
indices:
  - url: https://pypi.internal.example/simple
    username: ci-user
    password-secret: pypi_pass
    trust: true
pip:
  - fastapi
  - ./pyproject.toml
  - ./uv.lock
  - git+ssh://git@github.com/org/private-repo.git
project: ./app
labels:
  custom.ver: "${mopy.version}"
`))
	if err != nil {
		t.Fatalf("NewFromBytes: %v", err)
	}

	customCtx := llb.Local("custom-context")
	amd64 := ocispecs.Platform{OS: "linux", Architecture: "amd64"}
	out, err := BuildLLB(cfg, BuildOptions{
		TargetPlatform: &amd64,
		MainContext:    &customCtx,
		ExtraLabels:    map[string]string{"org.opencontainers.image.revision": "deadbeef"},
	})
	if err != nil {
		t.Fatalf("BuildLLB: %v", err)
	}

	ops := decodeOps(t, out.State)
	srcs := sourceIdentifiers(ops)
	if !containsSubstr(srcs, "ghcr.io/astral-sh/uv:latest") {
		t.Errorf("expected uv image source, got %v", srcs)
	}
	if !containsSubstr(srcs, "local://custom-context") {
		t.Errorf("expected custom-context local source, got %v", srcs)
	}

	var (
		sawUVInstall   bool
		sawUVCache     bool
		sawSSHMount    bool
		sawSecretNpmrc bool
		sawSecretEnv   bool
		sawSecretPypi  bool
		sawPyprojectRo bool
		sawLockfileRo  bool
	)

	for _, ex := range execOps(ops) {
		argsStr := strings.Join(ex.Meta.Args, " ")
		if strings.Contains(argsStr, "uv pip install --prefix /root/.local") {
			sawUVInstall = true
			if !strings.Contains(argsStr, "--allow-insecure-host") {
				t.Errorf("expected --allow-insecure-host for trusted uv index, got: %s", argsStr)
			}
			if !strings.Contains(argsStr, "/run/secrets/pypi_pass") {
				t.Errorf("expected secret path reference in shell command, got: %s", argsStr)
			}
		}

		for _, se := range ex.Secretenv {
			if se.ID == "api_token" && se.Name == "API_TOKEN" {
				sawSecretEnv = true
			}
		}

		for _, m := range ex.Mounts {
			if m.MountType == pb.MountType_CACHE && m.CacheOpt != nil && m.CacheOpt.ID == "uv-cache" {
				sawUVCache = true
			}
			if m.MountType == pb.MountType_SSH {
				sawSSHMount = true
			}
			if m.MountType == pb.MountType_SECRET && m.SecretOpt != nil {
				switch m.SecretOpt.ID {
				case "npmrc":
					if m.Dest == "/root/.npmrc" {
						sawSecretNpmrc = true
					}
				case "pypi_pass":
					sawSecretPypi = true
				}
			}
			if m.MountType == pb.MountType_BIND && m.Readonly {
				if m.Selector == "pyproject.toml" {
					sawPyprojectRo = true
				}
				if m.Selector == "uv.lock" {
					sawLockfileRo = true
				}
			}
		}
	}

	if !sawUVInstall {
		t.Error("expected uv pip install exec op")
	}
	if !sawUVCache {
		t.Error("expected uv-cache mount")
	}
	if !sawSSHMount {
		t.Error("expected SSH socket mount")
	}
	if !sawSecretNpmrc || !sawSecretEnv || !sawSecretPypi {
		t.Errorf("missing expected secrets: npmrc=%v env=%v pypi=%v",
			sawSecretNpmrc, sawSecretEnv, sawSecretPypi)
	}
	if !sawPyprojectRo || !sawLockfileRo {
		t.Errorf("expected readonly bind mounts for pyproject.toml (%v) and uv.lock (%v)", sawPyprojectRo, sawLockfileRo)
	}

	// Verify ocispecs.Image fields.
	imgCfg := out.ImageConfig.Config
	if imgCfg.User != "1000:1000" {
		t.Errorf("expected user 1000:1000, got %q", imgCfg.User)
	}
	if imgCfg.WorkingDir != "/app" {
		t.Errorf("expected workdir /app, got %q", imgCfg.WorkingDir)
	}
	if len(imgCfg.Entrypoint) != 1 || imgCfg.Entrypoint[0] != "uvicorn" {
		t.Errorf("unexpected entrypoint: %v", imgCfg.Entrypoint)
	}
	if len(imgCfg.Cmd) != 3 || imgCfg.Cmd[0] != "app:main" {
		t.Errorf("unexpected cmd: %v", imgCfg.Cmd)
	}
	if _, ok := imgCfg.ExposedPorts["8000/tcp"]; !ok {
		t.Errorf("expected 8000/tcp in ExposedPorts, got %v", imgCfg.ExposedPorts)
	}
	if _, ok := imgCfg.ExposedPorts["9090/udp"]; !ok {
		t.Errorf("expected 9090/udp in ExposedPorts, got %v", imgCfg.ExposedPorts)
	}
	if imgCfg.Labels["custom.ver"] != "v2" {
		t.Errorf("expected custom.ver=v2, got %q", imgCfg.Labels["custom.ver"])
	}
	if imgCfg.Labels["org.opencontainers.image.revision"] != "deadbeef" {
		t.Errorf("expected ExtraLabels revision=deadbeef, got %q", imgCfg.Labels["org.opencontainers.image.revision"])
	}

	// Verify Env is sorted deterministically.
	for i := 1; i < len(imgCfg.Env); i++ {
		if imgCfg.Env[i-1] >= imgCfg.Env[i] {
			t.Errorf("Env not sorted: %v", imgCfg.Env)
			break
		}
	}
}
