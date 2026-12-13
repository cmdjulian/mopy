[![Docker Pulls](https://badgen.net/docker/pulls/cmdjulian/mopy?icon=docker&label=pulls)](https://hub.docker.com/r/cmdjulian/mopy/)
[![Docker Stars](https://badgen.net/docker/stars/cmdjulian/mopy?icon=docker&label=stars)](https://hub.docker.com/r/cmdjulian/mopy/)
[![Docker Image Size](https://badgen.net/docker/size/cmdjulian/mopy?icon=docker&label=image%20size)](https://hub.docker.com/r/cmdjulian/mopy/)

# `mopy` - build Python-based container images the easy way

![](logo.png)

🐳 `mopy` is a YAML-based alternative to the `Dockerfile` for creating best-practice Python container images.  
As a BuildKit frontend, `mopy` does not need to be installed locally — it is seamlessly run by [Docker BuildKit](https://github.com/moby/buildkit) (and `docker build` / `docker buildx`).  
Package your Python application into minimal, non-root, multi-stage OCI images without writing a `Dockerfile`.

## Quickstart (30 seconds)

Create a `Mopyfile.yaml` next to your Python code (e.g. `app.py`):

```yaml
#syntax=cmdjulian/mopy

apiVersion: v2
python: "3.12"
package-manager: uv
pip:
  - fastapi
  - uvicorn
ports:
  - "8000"
project: app.py
```

Build and run with Docker:

```bash
docker build -t my-app:latest -f Mopyfile.yaml .
docker run --rm -p 8000:8000 my-app:latest
```

> [!NOTE]
> The `#syntax=cmdjulian/mopy` directive on line 1 tells BuildKit to fetch and execute the `mopy` frontend automatically. You can also pass `--build-arg BUILDKIT_SYNTAX=cmdjulian/mopy` instead of putting the directive in the file.

---

## Mopyfile v2 Reference

`Mopyfile.yaml` is a YAML DSL that compiles directly to a BuildKit LLB graph.

### Full Example (`apiVersion: v2`)

```yaml
#syntax=cmdjulian/mopy

apiVersion: v2
python: "3.12"
flavour: slim
build-deps:
  - build-essential
  - libopenblas-dev
runtime-deps:
  - libgomp1
envs:
  APP_ENV: ${build-arg}
  LOG_LEVEL: ${build-arg.CUSTOM_LOG_LEVEL}
indices:
  - url: https://pypi.example.com/simple
    username: ${build-arg.PYPI_USER}
    password: ${secret.pypi_token}
    trust: false
pip:
  - numpy==2.1.0
  - git+https://oauth2:${secret.git_token}@github.com/org/repo.git@main
  - git+ssh://git@github.com/org/private-repo.git
  - ./requirements.txt
  - ./my_local_pkg/
ports:
  - "8080/tcp"
sbom: true
labels:
  org.opencontainers.image.source: https://gitlab.com/org/app
  mopy.dependencies: ${mopy.sbom}
annotations:
  org.opencontainers.image.title: my-app
  org.opencontainers.image.revision: ${build-arg.GIT_SHA}
project: app/
```

### Top-Level Fields

| Field | Required | Since | Type | Default | Description |
|---|---|---|---|---|---|
| `apiVersion` | no | v1 | `enum: [v1, v2]` | `v1` | Mopyfile schema version. Must be `v2` to use v2 fields. |
| `python` | **yes** | v1 | `string` | — | Python version (`^[2-9](\.\d{1,2})?(\.\d{1,2})?$`, e.g. `"3"`, `"3.12"`, `"3.12.4"`). Quote minor versions like `"3.10"` so YAML does not parse them as floats. |
| `flavour` | no | v2 | `enum: [distroless, debian, slim, ubuntu, alpine]` | `distroless` | Base OS/runtime image flavour. |
| `package-manager` | no | v2 | `enum: [pip, uv]` | auto (`pip`) | Python package installer. When omitted, `mopy` auto-detects `uv` if `uv.lock` is present, otherwise defaults to `pip`. |
| `build-deps` | no | v1 | `string[]` | `[]` | OS packages (`apt` or `apk` depending on flavour) installed in the **builder** stage only. Not included in the final image. |
| `runtime-deps` | no | v2 | `string[]` | `[]` | OS packages installed in the **final runtime** image. Cannot be used with `flavour: distroless`. |
| `envs` | no | v1 | `map[string]string` | `{}` | Environment variables set in both the builder and runtime stages. Supports `${build-arg}`, `${build-arg.<NAME>}`, and `${mopy.*}` placeholders. |
| `indices` | no | v1 | [`Index[]`](#index) | `[]` | Additional PyPI package indices (`--extra-index-url`). |
| `pip` | no | v1 | `string[]` | `[]` | Python dependencies: PyPI specs, `git+https://`, `git+ssh://`, `http(s)://` wheels, or relative local paths (`./...`). Supports `${secret.<ID>}` and `${build-arg.<NAME>}` in URLs. |
| `ports` | no | v2 | `string[]` | `[]` | Container ports to expose in `port[/tcp\|udp]` format (`1`–`65535`; defaults to `/tcp` if omitted). |
| `sbom` | no | v1 | `boolean` | `true` | Adds the `mopy.sbom` OCI label containing a JSON array of `pip` entries (with credentials stripped). |
| `labels` | no | v1 | `map[string]string` | `{}` | Custom OCI labels (override auto-generated labels). Supports `${mopy.sbom}`, `${build-arg}`, `${build-arg.<NAME>}`, and `${<label-key>}` placeholders. |
| `annotations` | no | v2 | `map[string]string` | `{}` | Custom OCI image annotations attached to the final image. Supports `${build-arg}`, `${build-arg.<NAME>}`, `${mopy.*}`, and `${<label-key>}` placeholders. |
| `project` | no | v1 | `string` | — | Relative path to a `.py` file or directory. `mopy` automatically runs it as a non-root user (`65532:65532`); directories must contain `main.py`. |

#### `Index`

| Field | Required | Since | Type | Default | Description |
|---|---|---|---|---|---|
| `url` | **yes** | v1 | `string` (URI) | — | Index URL (scheme + host required, e.g. `https://pypi.org/simple`). |
| `username` | no | v1 | `string` | — | Username (or single-factor token when `password` is omitted). Supports `${build-arg.<NAME>}` and `${secret.<ID>}`. |
| `password` | no | v1 | `string` | — | Password. Supports `${secret.<ID>}` (recommended in v2 so credentials are mounted via BuildKit secrets and never stored in LLB or image history) or `${build-arg.<NAME>}`. |
| `trust` | no | v1 | `boolean` | `false` | Marks the index host as trusted (`--trusted-host` for `pip`, `--allow-insecure-host` for `uv`). |

### Package Manager Detection

When `package-manager` is omitted, `mopy` selects the installer using the following precedence:
1. **Explicit override**: `package-manager: pip` or `package-manager: uv` if set in `Mopyfile.yaml`.
2. **Lockfile detection**: `uv` if `uv.lock` is referenced in `pip:` (or present in the build context).
3. **Default**: `pip`.

### Placeholders (`${...}`)

`mopy` v2 supports placeholders across `envs`, `labels`, `annotations`, `indices`, and `pip`:

| Placeholder | Where Supported | Resolution |
|---|---|---|
| `${build-arg}` | `envs`, `labels`, `annotations` | Resolves `--build-arg <KEY>=...` using the map entry's own key (e.g. `APP_ENV: ${build-arg}` reads `--build-arg APP_ENV=...`). |
| `${build-arg.<NAME>}` | `envs`, `labels`, `annotations`, `indices`, `pip` | Resolves `--build-arg <NAME>=...` explicitly. |
| `${secret.<ID>}` | `indices[].username`, `indices[].password`, `pip` (`https://` / `git+https://` URLs) | Mounts BuildKit `--secret id=<ID>` during dependency installation without baking credentials into LLB, image history, or `mopy.sbom`. |
| `${mopy.sbom}`, `${mopy.version}`, `${mopy.python.version}` | `labels`, `envs`, `annotations` | Resolves built-in `mopy` metadata. |
| `${<label-key>}` | `labels`, `envs`, `annotations` | References another label defined in `labels`. |

### v1 Compatibility & Migration Notes

- **v1 files work as-is**: `apiVersion` defaults to `v1` when omitted, so existing v1 `Mopyfile.yaml` files remain valid without changes.
- **Opt-in to v2**: Set `apiVersion: v2` to unlock `flavour`, `package-manager`, `runtime-deps`, `ports`, `annotations`, and `${build-arg}` / `${secret.<ID>}` placeholders. Using any v2-only field under `apiVersion: v1` fails validation with an explicit error.
- **`-dockerfile` flag removed**: `mopy` v2 compiles directly to BuildKit LLB; the legacy `-dockerfile` CLI flag was removed and now exits with an error. Use `-llb` or `-inspect` instead.

---

## Flavour Comparison

`mopy` v2 supports five base image flavours via `flavour:` (requires `apiVersion: v2`):

| Flavour | Builder Image | Runtime Image | OS Pkg Manager | `runtime-deps` | Best For |
|---|---|---|---|---|---|
| `distroless` *(default)* | `python:<ver>` | `gcr.io/distroless/python3-debian11:nonroot` (`3.9`), `python3-debian12:nonroot` (`3.11`), `python3-debian13:nonroot` (`3.13`), or `cc-debian12:nonroot` + Python copied from `python:<ver>-slim` (all other versions) | `apt` (builder only) | No | Minimal attack surface; default for pure-Python or statically linked apps. |
| `slim` | `python:<ver>` | `python:<ver>-slim` | `apt` | Yes (`apt`) | Small Debian runtime when you need `runtime-deps` or a shell. |
| `debian` | `python:<ver>` | `python:<ver>` | `apt` | Yes (`apt`) | Full Debian runtime with standard system libraries. |
| `ubuntu` | `ubuntu:24.04` | `ubuntu:24.04` | `apt` | Yes (`apt`) | Ubuntu 24.04 LTS base and `apt` ecosystem. |
| `alpine` | `python:<ver>-alpine` | `python:<ver>-alpine` | `apk` | Yes (`apk`) | Smallest footprint with `apk` packages (uses musl libc). |

All non-distroless flavours automatically create and run as a `nonroot` user (`65532:65532`).

---

## BuildKit Features Guide

### `--secret` (Private PyPI & Git)

**Private PyPI index** using `${secret.<ID>}`:

```yaml
#syntax=cmdjulian/mopy
apiVersion: v2
python: "3.12"
indices:
  - url: https://pypi.internal.org/simple
    username: __token__
    password: ${secret.pypi_token}
pip:
  - my-private-pkg
```

Pass the secret at build time without baking it into the image or LLB definition:

```bash
PYPI_TOKEN=secret-value docker build --secret id=pypi_token,env=PYPI_TOKEN -f Mopyfile.yaml .
```

### `--build-arg` (Dynamic Values via `${build-arg}`)

```yaml
#syntax=cmdjulian/mopy
apiVersion: v2
python: "3.12"
envs:
  APP_ENV: ${build-arg}
  LOG_LEVEL: ${build-arg.TARGET_LOG_LEVEL}
project: app.py
```

```bash
docker build --build-arg APP_ENV=production --build-arg TARGET_LOG_LEVEL=info -f Mopyfile.yaml .
```

**Private `git+https://` or `.whl` dependencies** using `${secret.<ID>}`:

```yaml
#syntax=cmdjulian/mopy
apiVersion: v2
python: "3.12"
pip:
  - git+https://oauth2:${secret.git_token}@github.com/org/private-repo.git@main
  - https://token:${secret.whl_token}@company.org/simple/pkg.whl
```

`mopy` automatically mounts `--secret id=git_token` and `--secret id=whl_token` into an ephemeral `.netrc` during dependency installation and strips credentials from `mopy.sbom` and image history:

```bash
GIT_TOKEN=ghp_xxx WHL_TOKEN=yyy docker build \
  --secret id=git_token,env=GIT_TOKEN \
  --secret id=whl_token,env=WHL_TOKEN \
  -f Mopyfile.yaml .
```

### `--ssh` (Private `git+ssh://` Dependencies)

When `pip:` includes any `git+ssh://` dependency, `mopy` automatically installs `git`, `git-lfs`, and `openssh-client` in the builder stage and attaches BuildKit's SSH agent socket. Pass `--ssh default` when building:

```bash
eval "$(ssh-agent -s)"
ssh-add ~/.ssh/id_ed25519
docker build --ssh default -t my-app:latest -f Mopyfile.yaml .
```

### `--platform` (Multi-Platform Builds)

`mopy` resolves flavour base images and builds LLB graphs per target platform, supporting multi-arch builds via `docker buildx`:

```bash
docker buildx build --platform linux/amd64,linux/arm64 -t my-org/my-app:latest --push -f Mopyfile.yaml .
```

### Cache Mounts & Read-Only Manifests

`mopy` automatically wires persistent shared BuildKit cache mounts (`llb.CacheMountShared`) during builds:
- **Python packages**: `/root/.cache/pip` (`pip-cache`) for `pip`, or `/root/.cache/uv` (`uv-cache`) for `uv`
- **OS packages**: `/var/cache/apt` & `/var/lib/apt` (`apt-cache`, `apt-lib`) for `apt`, or `/var/cache/apk` (`apk-cache`) for `apk`
- **Dependency manifests**: local `requirements.txt`, `pyproject.toml`, and `*.lock` files in `pip:` are bind-mounted read-only rather than copied, keeping layer caching optimal.

### Subrequests (`outline` & `targets`)

`mopy` supports BuildKit `dockerui` subrequests so tooling can inspect a `Mopyfile.yaml` without running a full build:

```bash
docker buildx build --call=outline -f Mopyfile.yaml .
docker buildx build --call=targets -f Mopyfile.yaml .
```

---

## CLI & Developer Docs

### Install

```bash
go install gitlab.com/cmdjulian/mopy/cmd/mopy@latest
```

### CLI Flags

| Flag | Type | Default | Description |
|---|---|---|---|
| `-llb` | `bool` | `false` | Print generated BuildKit LLB protobuf to stdout. |
| `-inspect` | `bool` | `false` | Print generated OCI image config JSON to stdout. |
| `-buildkit` | `bool` | `true` | Connect to BuildKit via gRPC gateway and run the build. |
| `-filename` | `string` | `Mopyfile.yaml` | Path to the Mopyfile to read. |
| `-dockerfile` | `bool` | `false` | **Removed in v2.** Passing this flag exits with an error; use `-llb` or `-inspect`. |

### Running Tests

```bash
go test -race ./...
```

### Local BuildKit Inspection & Builds

Inspect the generated OCI image config without a BuildKit daemon:

```bash
go run ./cmd/mopy -buildkit=false -inspect -filename example/full/Mopyfile.yaml
```

Dump the generated LLB graph as JSON using `buildctl`:

```bash
go run ./cmd/mopy -llb -buildkit=false -filename example/full/Mopyfile.yaml \
  | buildctl debug dump-llb \
  | jq .
```

Run a local BuildKit container and build an image from generated LLB:

```bash
docker run --rm --privileged -d --name buildkit moby/buildkit
export BUILDKIT_HOST=docker-container://buildkit

go run ./cmd/mopy -llb -buildkit=false -filename example/full/Mopyfile.yaml \
  | buildctl build \
      --local context=example/full/ \
      --output type=docker,name=full:latest \
  | docker load
```

## Credits

- https://earthly.dev/blog/compiling-containers-dockerfiles-llvm-and-buildkit/
- https://github.com/moby/buildkit/blob/master/docs/merge%2Bdiff.md
- https://github.com/moby/buildkit/blob/master/frontend/dockerfile/docs/syntax.md
- https://gitlab.wikimedia.org/repos/releng/blubber
