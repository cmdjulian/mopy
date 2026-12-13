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
	if !containsSubstr(srcs, "gcr.io/distroless/python3-debian11:nonroot") {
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
ports:
  - "8000"
  - "9090/udp"
indices:
  - url: https://pypi.internal.example/simple
    username: ci-user
    password: "${secret.pypi_pass}"
    trust: true
pip:
  - fastapi
  - ./pyproject.toml
  - ./uv.lock
  - git+ssh://git@github.com/org/private-repo.git
  - git+https://oauth2:${secret.git_token}@gitlab.com/org/private-http.git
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
		sawSecretPypi  bool
		sawSecretGit   bool
		sawNetrcSetup  bool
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
			if strings.Contains(argsStr, "trap 'rm -f /root/.netrc' EXIT") &&
				strings.Contains(argsStr, "/run/secrets/pypi_pass") &&
				strings.Contains(argsStr, "/run/secrets/git_token") &&
				strings.Contains(argsStr, "chmod 600 /root/.netrc") {
				sawNetrcSetup = true
			}
			if strings.Contains(argsStr, "oauth2:") || strings.Contains(argsStr, "ci-user@") {
				t.Errorf("expected credentials stripped from URLs in ExecOp args, got: %s", argsStr)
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
				case "pypi_pass":
					if m.Dest == "/run/secrets/pypi_pass" {
						sawSecretPypi = true
					}
				case "git_token":
					if m.Dest == "/run/secrets/git_token" {
						sawSecretGit = true
					}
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
	if !sawSecretPypi || !sawSecretGit {
		t.Errorf("missing expected secrets: pypi=%v git=%v", sawSecretPypi, sawSecretGit)
	}
	if !sawNetrcSetup {
		t.Error("expected ephemeral .netrc setup in sh -c")
	}
	if !sawPyprojectRo || !sawLockfileRo {
		t.Errorf("expected readonly bind mounts for pyproject.toml (%v) and uv.lock (%v)", sawPyprojectRo, sawLockfileRo)
	}

	// Verify ocispecs.Image fields use automatic non-root and project-derived values.
	imgCfg := out.ImageConfig.Config
	if imgCfg.User != "65532:65532" {
		t.Errorf("expected user 65532:65532, got %q", imgCfg.User)
	}
	if imgCfg.WorkingDir != "/home/nonroot/app" {
		t.Errorf("expected workdir /home/nonroot/app, got %q", imgCfg.WorkingDir)
	}
	if len(imgCfg.Entrypoint) != 1 || imgCfg.Entrypoint[0] != "python" {
		t.Errorf("unexpected entrypoint: %v", imgCfg.Entrypoint)
	}
	if len(imgCfg.Cmd) != 1 || imgCfg.Cmd[0] != "main.py" {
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
	if strings.Contains(imgCfg.Labels["mopy.sbom"], "secret.") || strings.Contains(imgCfg.Labels["mopy.sbom"], "oauth2") {
		t.Errorf("mopy.sbom must not contain secrets or credentials, got: %s", imgCfg.Labels["mopy.sbom"])
	}

	// Verify Env is sorted deterministically.
	for i := 1; i < len(imgCfg.Env); i++ {
		if imgCfg.Env[i-1] >= imgCfg.Env[i] {
			t.Errorf("Env not sorted: %v", imgCfg.Env)
			break
		}
	}
}

func TestBuildLLBDistrolessMultiVersionAndArchFallback(t *testing.T) {
	amd64 := ocispecs.Platform{OS: "linux", Architecture: "amd64"}
	arm64 := ocispecs.Platform{OS: "linux", Architecture: "arm64"}

	cases := []struct {
		python      string
		platform    ocispecs.Platform
		expectedImg string
		expectSlim  bool
		expectCopy  bool
	}{
		{"3.9", amd64, "gcr.io/distroless/python3-debian11:nonroot", false, false},
		{"3.11", arm64, "gcr.io/distroless/python3-debian12:nonroot", false, false},
		{"3.13", amd64, "gcr.io/distroless/python3-debian13:nonroot", false, false},
		{"3.12", amd64, "gcr.io/distroless/cc-debian12:nonroot", true, true},
		{"3.12", ocispecs.Platform{OS: "linux", Architecture: "386"}, "python:3.12-slim", true, false},
		{"3.12", ocispecs.Platform{OS: "linux", Architecture: "arm", Variant: "v6"}, "python:3.12-slim", true, false},
		{"3.12", ocispecs.Platform{OS: "linux", Architecture: "riscv64"}, "python:3.12-slim", true, false},
	}

	for _, tc := range cases {
		t.Run(tc.python+"_"+tc.platform.Architecture+tc.platform.Variant, func(t *testing.T) {
			cfg, err := config.NewFromBytes([]byte(`
apiVersion: v2
python: "` + tc.python + `"
flavour: distroless
`))
			if err != nil {
				t.Fatalf("NewFromBytes: %v", err)
			}

			out, err := BuildLLB(cfg, BuildOptions{TargetPlatform: &tc.platform})
			if err != nil {
				t.Fatalf("BuildLLB: %v", err)
			}

			ops := decodeOps(t, out.State)
			srcs := sourceIdentifiers(ops)
			if !containsSubstr(srcs, tc.expectedImg) {
				t.Errorf("expected image %q in %v", tc.expectedImg, srcs)
			}
			if tc.expectSlim && !containsSubstr(srcs, "python:"+tc.python+"-slim") {
				t.Errorf("expected python:%s-slim source in %v", tc.python, srcs)
			}
			if tc.expectCopy {
				var sawPythonLibCopy bool
				for _, op := range ops {
					if fop := op.GetFile(); fop != nil {
						for _, act := range fop.Actions {
							if cp := act.GetCopy(); cp != nil && strings.Contains(cp.Dest, "/usr/local/lib/python") {
								sawPythonLibCopy = true
							}
						}
					}
				}
				if !sawPythonLibCopy {
					t.Error("expected FileOp copying /usr/local/lib/python<major.minor> into cc-debian12")
				}
			}
		})
	}
}

func TestBuildLLBPlaceholdersAndAnnotations(t *testing.T) {
	cfg, err := config.NewFromBytes([]byte(`
apiVersion: v2
python: "3.12"
flavour: slim
envs:
  APP_VERSION: "${build-arg}"
  GIT_SHA: "${build-arg.COMMIT_SHA}"
  PY_VER: "${mopy.python.version}"
  FROM_LABEL: "${org.opencontainers.image.source}"
labels:
  org.opencontainers.image.source: "${build-arg.REPO_URL}"
  custom.chain: "py-${mopy.python.version}-${org.opencontainers.image.source}"
annotations:
  org.opencontainers.image.version: "${build-arg.APP_VERSION}"
  org.opencontainers.image.source: "${org.opencontainers.image.source}"
  com.example.sbom: "${mopy.sbom}"
  com.example.api: "${mopy.version}"
indices:
  - url: "https://${build-arg.PYPI_HOST}/simple"
    username: "${build-arg.PYPI_USER}"
    password: "${secret.pypi_pass}"
pip:
  - "${build-arg.EXTRA_PKG}"
`))
	if err != nil {
		t.Fatalf("NewFromBytes: %v", err)
	}

	out, err := BuildLLB(cfg, BuildOptions{
		BuildArgs: map[string]string{
			"APP_VERSION": "1.2.3",
			"COMMIT_SHA":  "abc123",
			"REPO_URL":    "https://gitlab.com/cmdjulian/mopy",
			"PYPI_HOST":   "pypi.corp.internal",
			"PYPI_USER":   "bot",
			"EXTRA_PKG":   "httpx==0.27.0",
		},
	})
	if err != nil {
		t.Fatalf("BuildLLB: %v", err)
	}

	// Check labels.
	labels := out.ImageConfig.Config.Labels
	if labels["org.opencontainers.image.source"] != "https://gitlab.com/cmdjulian/mopy" {
		t.Errorf("unexpected label source: %q", labels["org.opencontainers.image.source"])
	}
	if labels["custom.chain"] != "py-3.12-https://gitlab.com/cmdjulian/mopy" {
		t.Errorf("unexpected chained label: %q", labels["custom.chain"])
	}

	// Check annotations.
	if out.Annotations["org.opencontainers.image.version"] != "1.2.3" {
		t.Errorf("unexpected annotation version: %q", out.Annotations["org.opencontainers.image.version"])
	}
	if out.Annotations["org.opencontainers.image.source"] != "https://gitlab.com/cmdjulian/mopy" {
		t.Errorf("unexpected annotation source: %q", out.Annotations["org.opencontainers.image.source"])
	}
	if out.Annotations["com.example.api"] != "v2" {
		t.Errorf("unexpected annotation api: %q", out.Annotations["com.example.api"])
	}
	if out.Annotations["com.example.sbom"] == "" || out.Annotations["com.example.sbom"] == "${mopy.sbom}" {
		t.Errorf("expected expanded mopy.sbom in annotation, got %q", out.Annotations["com.example.sbom"])
	}

	// Check envs.
	envMap := make(map[string]string)
	for _, e := range out.ImageConfig.Config.Env {
		k, v, _ := strings.Cut(e, "=")
		envMap[k] = v
	}
	if envMap["APP_VERSION"] != "1.2.3" {
		t.Errorf("expected APP_VERSION=1.2.3, got %q", envMap["APP_VERSION"])
	}
	if envMap["GIT_SHA"] != "abc123" {
		t.Errorf("expected GIT_SHA=abc123, got %q", envMap["GIT_SHA"])
	}
	if envMap["PY_VER"] != "3.12" {
		t.Errorf("expected PY_VER=3.12, got %q", envMap["PY_VER"])
	}
	if envMap["FROM_LABEL"] != "https://gitlab.com/cmdjulian/mopy" {
		t.Errorf("expected FROM_LABEL=https://gitlab.com/cmdjulian/mopy, got %q", envMap["FROM_LABEL"])
	}

	// Check pip and index build-arg expansion.
	ops := decodeOps(t, out.State)
	var sawResolvedPipAndIndex bool
	for _, ex := range execOps(ops) {
		argsStr := strings.Join(ex.Meta.Args, " ")
		if strings.Contains(argsStr, "https://pypi.corp.internal/simple") &&
			strings.Contains(argsStr, "httpx==0.27.0") &&
			strings.Contains(argsStr, "'bot'") {
			sawResolvedPipAndIndex = true
		}
	}
	if !sawResolvedPipAndIndex {
		t.Error("expected build-arg placeholders resolved in pip and index args")
	}
}

func TestBuildLLBUVLockAutoDetection(t *testing.T) {
	cfgAuto, err := config.NewFromBytes([]byte(`
apiVersion: v2
python: "3.12"
flavour: slim
pip:
  - flask
`))
	if err != nil {
		t.Fatalf("NewFromBytes: %v", err)
	}

	outUV, err := BuildLLB(cfgAuto, BuildOptions{HasUVLock: true})
	if err != nil {
		t.Fatalf("BuildLLB HasUVLock=true: %v", err)
	}
	srcsUV := sourceIdentifiers(decodeOps(t, outUV.State))
	if !containsSubstr(srcsUV, "ghcr.io/astral-sh/uv:latest") {
		t.Errorf("expected uv auto-detection when HasUVLock=true, got %v", srcsUV)
	}

	// Explicit package-manager: pip must override HasUVLock=true.
	cfgExplicitPip, err := config.NewFromBytes([]byte(`
apiVersion: v2
python: "3.12"
flavour: slim
package-manager: pip
pip:
  - flask
`))
	if err != nil {
		t.Fatalf("NewFromBytes: %v", err)
	}
	outPip, err := BuildLLB(cfgExplicitPip, BuildOptions{HasUVLock: true})
	if err != nil {
		t.Fatalf("BuildLLB explicit pip: %v", err)
	}
	srcsPip := sourceIdentifiers(decodeOps(t, outPip.State))
	if containsSubstr(srcsPip, "ghcr.io/astral-sh/uv:latest") {
		t.Errorf("expected explicit pip to override HasUVLock=true, got %v", srcsPip)
	}
}
