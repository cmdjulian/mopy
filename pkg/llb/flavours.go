package llb

import (
	"fmt"
	"strings"

	"github.com/moby/buildkit/client/llb"
	ocispecs "github.com/opencontainers/image-spec/specs-go/v1"
	"gitlab.com/cmdjulian/mopy/pkg/config"
)

const (
	distroless39Image = "gcr.io/distroless/python3:nonroot@sha256:49aeb0efbe5c01375e6d747c138c87cf89c6aa4dc5daac955b9afb6aba4027e4"
	ubuntuBaseImage   = "ubuntu:24.04"
	uvImage           = "ghcr.io/astral-sh/uv:latest"
)

// FlavourSpec describes the base images and OS tooling for a mopy flavour.
type FlavourSpec struct {
	Name               string
	BuilderImage       string
	RuntimeImage       string
	PkgManager         string // "apt" or "apk"
	IsAlpine           bool
	NeedsNonrootSetup  bool
	NeedsPythonInstall bool
}

// resolveFlavour maps cfg.Flavour, cfg.PythonVersion, and target platform to a FlavourSpec.
func resolveFlavour(cfg *config.Config, platform ocispecs.Platform) (FlavourSpec, error) {
	flavour := cfg.Flavour
	if flavour == "" {
		flavour = "distroless"
	}

	switch flavour {
	case "distroless":
		spec := FlavourSpec{
			Name:         "distroless",
			BuilderImage: fmt.Sprintf("python:%s", cfg.PythonVersion),
			PkgManager:   "apt",
		}
		if strings.HasPrefix(cfg.PythonVersion, "3.9") && (platform.Architecture == "amd64" || platform.Architecture == "arm64") {
			spec.RuntimeImage = distroless39Image
			spec.NeedsNonrootSetup = false
		} else {
			spec.RuntimeImage = fmt.Sprintf("python:%s-slim", cfg.PythonVersion)
			spec.NeedsNonrootSetup = true
		}
		return spec, nil

	case "debian":
		return FlavourSpec{
			Name:              "debian",
			BuilderImage:      fmt.Sprintf("python:%s", cfg.PythonVersion),
			RuntimeImage:      fmt.Sprintf("python:%s", cfg.PythonVersion),
			PkgManager:        "apt",
			NeedsNonrootSetup: true,
		}, nil

	case "slim":
		return FlavourSpec{
			Name:              "slim",
			BuilderImage:      fmt.Sprintf("python:%s", cfg.PythonVersion),
			RuntimeImage:      fmt.Sprintf("python:%s-slim", cfg.PythonVersion),
			PkgManager:        "apt",
			NeedsNonrootSetup: true,
		}, nil

	case "ubuntu":
		return FlavourSpec{
			Name:               "ubuntu",
			BuilderImage:       ubuntuBaseImage,
			RuntimeImage:       ubuntuBaseImage,
			PkgManager:         "apt",
			NeedsNonrootSetup:  true,
			NeedsPythonInstall: true,
		}, nil

	case "alpine":
		return FlavourSpec{
			Name:              "alpine",
			BuilderImage:      fmt.Sprintf("python:%s-alpine", cfg.PythonVersion),
			RuntimeImage:      fmt.Sprintf("python:%s-alpine", cfg.PythonVersion),
			PkgManager:        "apk",
			IsAlpine:          true,
			NeedsNonrootSetup: true,
		}, nil

	default:
		return FlavourSpec{}, fmt.Errorf("unsupported flavour %q", flavour)
	}
}

func setupBuilderBase(spec FlavourSpec, platform ocispecs.Platform) llb.State {
	state := llb.Image(spec.BuilderImage, llb.Platform(platform), llb.WithCustomNamef("builder base %s", spec.BuilderImage))
	if spec.NeedsPythonInstall {
		state = installOSPackages(
			state,
			spec.PkgManager,
			[]string{"python3", "python3-pip", "python3-venv", "python-is-python3"},
			platform,
			"install python3 on ubuntu builder",
		)
	}
	return state
}

func setupRuntimeBase(cfg *config.Config, spec FlavourSpec, platform ocispecs.Platform) llb.State {
	state := llb.Image(spec.RuntimeImage, llb.Platform(platform), llb.WithCustomNamef("runtime base %s", spec.RuntimeImage))

	if spec.NeedsPythonInstall {
		state = installOSPackages(
			state,
			spec.PkgManager,
			[]string{"python3", "python-is-python3"},
			platform,
			"install python3 on ubuntu runtime",
		)
	}

	if len(cfg.RuntimeDeps) > 0 && spec.Name != "distroless" {
		state = installOSPackages(
			state,
			spec.PkgManager,
			cfg.RuntimeDeps,
			platform,
			"install runtime-deps",
		)
	}

	if spec.NeedsNonrootSetup {
		var cmd string
		if spec.IsAlpine {
			cmd = "addgroup -g 65532 -S nonroot && adduser -u 65532 -S nonroot -G nonroot -h /home/nonroot"
		} else {
			cmd = "useradd --uid=65532 --user-group --home-dir=/home/nonroot --create-home nonroot"
		}
		state = state.Run(
			llb.Args([]string{"sh", "-c", cmd}),
			llb.Platform(platform),
			llb.WithCustomName("create nonroot user"),
		).Root()
	}

	return state
}

func installOSPackages(state llb.State, pkgManager string, pkgs []string, platform ocispecs.Platform, customName string) llb.State {
	if len(pkgs) == 0 {
		return state
	}

	quoted := shellJoin(pkgs)
	switch pkgManager {
	case "apk":
		return state.Run(
			llb.Args([]string{"sh", "-c", "apk add --cache-dir /var/cache/apk " + quoted}),
			llb.AddMount("/var/cache/apk", llb.Scratch(), llb.AsPersistentCacheDir("apk-cache", llb.CacheMountShared)),
			llb.Platform(platform),
			llb.WithCustomName(customName),
		).Root()
	default: // "apt"
		return state.Run(
			llb.Args([]string{"sh", "-c", "apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends " + quoted}),
			llb.AddMount("/var/cache/apt", llb.Scratch(), llb.AsPersistentCacheDir("apt-cache", llb.CacheMountShared)),
			llb.AddMount("/var/lib/apt", llb.Scratch(), llb.AsPersistentCacheDir("apt-lib", llb.CacheMountShared)),
			llb.Platform(platform),
			llb.WithCustomName(customName),
		).Root()
	}
}

func installUV(state llb.State, platform ocispecs.Platform) llb.State {
	uv := llb.Image(uvImage, llb.Platform(platform), llb.WithCustomName("fetch uv binary"))
	return state.File(
		llb.Copy(uv, "/uv", "/usr/local/bin/uv"),
		llb.WithCustomName("install uv"),
	)
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}

func shellJoin(args []string) string {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = shellQuote(a)
	}
	return strings.Join(quoted, " ")
}
