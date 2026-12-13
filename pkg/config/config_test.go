package config

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func TestNewFromBytes(t *testing.T) {
	t.Run("minimal valid config", func(t *testing.T) {
		cfg, err := NewFromBytes([]byte("python: \"3.11\"\n"))
		if err != nil {
			t.Fatalf("NewFromBytes() unexpected error: %v", err)
		}
		if cfg.PythonVersion != "3.11" {
			t.Errorf("PythonVersion = %q, want %q", cfg.PythonVersion, "3.11")
		}
		if cfg.ApiVersion != "v1" {
			t.Errorf("ApiVersion = %q, want %q", cfg.ApiVersion, "v1")
		}
		if cfg.Project != "" {
			t.Errorf("Project = %q, want empty", cfg.Project)
		}
		if cfg.Sbom == nil || !*cfg.Sbom {
			t.Errorf("Sbom = %v, want true", cfg.Sbom)
		}
		if cfg.Flavour != "distroless" {
			t.Errorf("Flavour = %q, want %q", cfg.Flavour, "distroless")
		}
		if cfg.PackageManager != "" {
			t.Errorf("PackageManager = %q, want empty", cfg.PackageManager)
		}
	})

	t.Run("full config", func(t *testing.T) {
		yamlData := `
apiVersion: v1
python: 3.9.2
build-deps:
  - libopenblas-dev
  - gfortran
envs:
  FOO: bar
indices:
  - url: https://pypi.example.com/simple
    username: alice
    password: secret
    trust: true
pip:
  - numpy==1.22
  - ./requirements.txt
project: app/
labels:
  org.opencontainers.image.title: mopy-test
sbom: false
`
		cfg, err := NewFromBytes([]byte(yamlData))
		if err != nil {
			t.Fatalf("NewFromBytes() unexpected error: %v", err)
		}
		if cfg.ApiVersion != "v1" {
			t.Errorf("ApiVersion = %q, want %q", cfg.ApiVersion, "v1")
		}
		if cfg.PythonVersion != "3.9.2" {
			t.Errorf("PythonVersion = %q, want %q", cfg.PythonVersion, "3.9.2")
		}
		if !reflect.DeepEqual(cfg.Apt, []string{"libopenblas-dev", "gfortran"}) {
			t.Errorf("Apt = %v, want [libopenblas-dev gfortran]", cfg.Apt)
		}
		if !reflect.DeepEqual(cfg.Envs, map[string]string{"FOO": "bar"}) {
			t.Errorf("Envs = %v, want map[FOO:bar]", cfg.Envs)
		}
		wantIndices := []Index{{
			Url:      "https://pypi.example.com/simple",
			Username: "alice",
			Password: "secret",
			Trust:    true,
		}}
		if !reflect.DeepEqual(cfg.Indices, wantIndices) {
			t.Errorf("Indices = %+v, want %+v", cfg.Indices, wantIndices)
		}
		if !reflect.DeepEqual(cfg.PipDependencies, []string{"numpy==1.22", "./requirements.txt"}) {
			t.Errorf("PipDependencies = %v, want [numpy==1.22 ./requirements.txt]", cfg.PipDependencies)
		}
		if cfg.Project != "./app/" {
			t.Errorf("Project = %q, want %q", cfg.Project, "./app/")
		}
		if !reflect.DeepEqual(cfg.Labels, map[string]string{"org.opencontainers.image.title": "mopy-test"}) {
			t.Errorf("Labels = %v", cfg.Labels)
		}
		if cfg.Sbom == nil || *cfg.Sbom != false {
			t.Errorf("Sbom = %v, want false", cfg.Sbom)
		}
	})

	t.Run("full v2 config", func(t *testing.T) {
		yamlData := `
apiVersion: v2
python: "3.12"
flavour: slim
package-manager: uv
build-deps:
  - gcc
runtime-deps:
  - libpq5
ports:
  - "8000"
  - "8443/tcp"
  - "5353/udp"
annotations:
  org.opencontainers.image.title: mopy-v2
  org.opencontainers.image.description: ${mopy.sbom}
indices:
  - url: https://pypi.internal.example/simple
    username: ci
    password: ${secret.pypi_pass}
    trust: false
pip:
  - fastapi>=0.110
project: src/
sbom: true
`
		cfg, err := NewFromBytes([]byte(yamlData))
		if err != nil {
			t.Fatalf("NewFromBytes() unexpected error: %v", err)
		}
		if cfg.ApiVersion != "v2" {
			t.Errorf("ApiVersion = %q, want v2", cfg.ApiVersion)
		}
		if cfg.Flavour != "slim" {
			t.Errorf("Flavour = %q, want slim", cfg.Flavour)
		}
		if cfg.PackageManager != "uv" {
			t.Errorf("PackageManager = %q, want uv", cfg.PackageManager)
		}
		if !reflect.DeepEqual(cfg.RuntimeDeps, []string{"libpq5"}) {
			t.Errorf("RuntimeDeps = %v, want [libpq5]", cfg.RuntimeDeps)
		}
		if !reflect.DeepEqual(cfg.Ports, []string{"8000", "8443/tcp", "5353/udp"}) {
			t.Errorf("Ports = %v", cfg.Ports)
		}
		wantAnnotations := map[string]string{
			"org.opencontainers.image.title":       "mopy-v2",
			"org.opencontainers.image.description": "${mopy.sbom}",
		}
		if !reflect.DeepEqual(cfg.Annotations, wantAnnotations) {
			t.Errorf("Annotations = %+v, want %+v", cfg.Annotations, wantAnnotations)
		}
		wantIndices := []Index{{
			Url:      "https://pypi.internal.example/simple",
			Username: "ci",
			Password: "${secret.pypi_pass}",
			Trust:    false,
		}}
		if !reflect.DeepEqual(cfg.Indices, wantIndices) {
			t.Errorf("Indices = %+v, want %+v", cfg.Indices, wantIndices)
		}
		if cfg.Project != "./src/" {
			t.Errorf("Project = %q, want ./src/", cfg.Project)
		}
	})

	t.Run("invalid yaml", func(t *testing.T) {
		_, err := NewFromBytes([]byte("python: [unclosed\n"))
		if err == nil {
			t.Fatal("NewFromBytes() expected error for invalid YAML, got nil")
		}
	})

	t.Run("validation failure", func(t *testing.T) {
		_, err := NewFromBytes([]byte("apiVersion: v1\n"))
		if err == nil {
			t.Fatal("NewFromBytes() expected validation error for missing python, got nil")
		}
	})
}

func TestNewFromFilename(t *testing.T) {
	t.Run("valid file", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "Mopyfile.yaml")
		if err := os.WriteFile(path, []byte("python: 3.11\nproject: main.py\n"), 0644); err != nil {
			t.Fatal(err)
		}
		cfg, err := NewFromFilename(path)
		if err != nil {
			t.Fatalf("NewFromFilename() unexpected error: %v", err)
		}
		if cfg.PythonVersion != "3.11" || cfg.Project != "./main.py" {
			t.Errorf("got PythonVersion=%q Project=%q, want 3.11 and ./main.py", cfg.PythonVersion, cfg.Project)
		}
	})

	t.Run("nonexistent file", func(t *testing.T) {
		_, err := NewFromFilename(filepath.Join(t.TempDir(), "missing.yaml"))
		if err == nil {
			t.Fatal("NewFromFilename() expected error for missing file, got nil")
		}
	})

	t.Run("invalid yaml file", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "bad.yaml")
		if err := os.WriteFile(path, []byte(":\n\t: ["), 0644); err != nil {
			t.Fatal(err)
		}
		_, err := NewFromFilename(path)
		if err == nil {
			t.Fatal("NewFromFilename() expected error for invalid YAML file, got nil")
		}
	})
}

func TestValidate(t *testing.T) {
	t.Run("apiVersion", func(t *testing.T) {
		valid := []string{"", "v1", "v2"}
		for _, v := range valid {
			c := &Config{ApiVersion: v, PythonVersion: "3.11"}
			if err := c.Validate(); err != nil {
				t.Errorf("Validate() with ApiVersion=%q unexpected error: %v", v, err)
			}
		}

		invalid := []string{"v3", "1", "V1", "beta"}
		for _, v := range invalid {
			c := &Config{ApiVersion: v, PythonVersion: "3.11"}
			if err := c.Validate(); err == nil {
				t.Errorf("Validate() with ApiVersion=%q expected error, got nil", v)
			}
		}
	})

	t.Run("python version", func(t *testing.T) {
		valid := []string{"2", "3", "3.9", "3.11", "3.12", "3.9.2", "3.10.12", "9.99.99"}
		for _, py := range valid {
			c := &Config{PythonVersion: py}
			if err := c.Validate(); err != nil {
				t.Errorf("Validate() with PythonVersion=%q unexpected error: %v", py, err)
			}
		}

		invalid := []string{"", "1", "1.0", "0.9", "10.0", "3.100", "3.9.2.1", "3.", ".9", "v3.9", "3.9a1", "python3.9"}
		for _, py := range invalid {
			c := &Config{PythonVersion: py}
			if err := c.Validate(); err == nil {
				t.Errorf("Validate() with PythonVersion=%q expected error, got nil", py)
			}
		}
	})

	t.Run("local dependency paths", func(t *testing.T) {
		valid := &Config{
			PythonVersion:   "3.11",
			PipDependencies: []string{"./requirements.txt", "./sub/pkg", "../other", "numpy==1.22"},
		}
		if err := valid.Validate(); err != nil {
			t.Errorf("Validate() unexpected error for relative paths: %v", err)
		}

		invalid := &Config{
			PythonVersion:   "3.11",
			PipDependencies: []string{"numpy", "/abs/one", "/abs/two"},
		}
		err := invalid.Validate()
		if err == nil {
			t.Fatal("Validate() expected error for absolute pip paths, got nil")
		}
		if !strings.Contains(err.Error(), "/abs/one, /abs/two") {
			t.Errorf("Validate() error = %q, want it to list both invalid paths", err.Error())
		}
	})

	t.Run("project path normalization", func(t *testing.T) {
		tests := []struct {
			name        string
			project     string
			wantProject string
			wantErr     bool
		}{
			{name: "empty", project: "", wantProject: ""},
			{name: "relative file without dot slash", project: "main.py", wantProject: "./main.py"},
			{name: "relative dir without dot slash", project: "my-app/", wantProject: "./my-app/"},
			{name: "already dot slash prefixed", project: "./app", wantProject: "./app"},
			{name: "absolute path", project: "/app", wantErr: true},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				c := &Config{PythonVersion: "3.11", Project: tt.project}
				err := c.Validate()
				if tt.wantErr {
					if err == nil {
						t.Fatalf("Validate() expected error for project %q, got nil", tt.project)
					}
					return
				}
				if err != nil {
					t.Fatalf("Validate() unexpected error: %v", err)
				}
				if c.Project != tt.wantProject {
					t.Errorf("Project = %q, want %q", c.Project, tt.wantProject)
				}
			})
		}
	})

	t.Run("index and dependency URLs", func(t *testing.T) {
		invalidIndices := [][]Index{
			{{Url: ""}},
			{{Url: "not-a-url"}},
			{{Url: "https://"}},
			{{Url: "://bad-url"}},
		}
		for _, indices := range invalidIndices {
			c := &Config{PythonVersion: "3.11", Indices: indices}
			if err := c.Validate(); err == nil {
				t.Errorf("Validate() expected error for invalid index %+v, got nil", indices)
			}
		}

		invalidDeps := []string{
			"http://",
			"https://:bad",
			"git+https://",
		}
		for _, dep := range invalidDeps {
			c := &Config{PythonVersion: "3.11", PipDependencies: []string{dep}}
			if err := c.Validate(); err == nil {
				t.Errorf("Validate() expected error for invalid dep URL %q, got nil", dep)
			}
		}

		placeholderCfg := &Config{
			ApiVersion:    "v2",
			PythonVersion: "3.11",
			Indices:       []Index{{Url: "https://${build-arg.PYPI_HOST}/simple"}},
			PipDependencies: []string{
				"git+https://oauth2:${secret.git_token}@gitlab.com/org/private-http.git",
				"https://${build-arg.PKG_HOST}/pkg.whl",
			},
		}
		if err := placeholderCfg.Validate(); err != nil {
			t.Errorf("Validate() unexpected error for URLs with placeholders: %v", err)
		}
	})

	t.Run("v2 flavour and package-manager", func(t *testing.T) {
		for _, f := range []string{"distroless", "debian", "slim", "ubuntu", "alpine"} {
			c := &Config{ApiVersion: "v2", PythonVersion: "3.11", Flavour: f}
			if err := c.Validate(); err != nil {
				t.Errorf("Validate() unexpected error for flavour %q: %v", f, err)
			}
		}
		for _, pm := range []string{"pip", "uv"} {
			c := &Config{ApiVersion: "v2", PythonVersion: "3.11", PackageManager: pm}
			if err := c.Validate(); err != nil {
				t.Errorf("Validate() unexpected error for package-manager %q: %v", pm, err)
			}
		}

		if err := (&Config{ApiVersion: "v2", PythonVersion: "3.11", Flavour: "centos"}).Validate(); err == nil {
			t.Error("expected error for invalid flavour")
		}
		if err := (&Config{ApiVersion: "v2", PythonVersion: "3.11", PackageManager: "poetry"}).Validate(); err == nil {
			t.Error("expected error for invalid package-manager")
		}
	})

	t.Run("v2 runtime-deps", func(t *testing.T) {
		// Allowed on non-distroless
		c := &Config{ApiVersion: "v2", PythonVersion: "3.11", Flavour: "debian", RuntimeDeps: []string{"curl"}}
		if err := c.Validate(); err != nil {
			t.Errorf("unexpected error: %v", err)
		}

		// Rejected on distroless (explicit or empty)
		for _, flavour := range []string{"", "distroless"} {
			bad := &Config{ApiVersion: "v2", PythonVersion: "3.11", Flavour: flavour, RuntimeDeps: []string{"curl"}}
			if err := bad.Validate(); err == nil {
				t.Errorf("expected error for runtime-deps with flavour %q", flavour)
			}
		}

		// Rejected empty entry
		badEntry := &Config{ApiVersion: "v2", PythonVersion: "3.11", Flavour: "alpine", RuntimeDeps: []string{"  "}}
		if err := badEntry.Validate(); err == nil {
			t.Error("expected error for empty runtime-deps entry")
		}
	})

	t.Run("v2 ports", func(t *testing.T) {
		valid := []string{"80", "8080/tcp", "53/udp", "1", "65535"}
		for _, p := range valid {
			c := &Config{ApiVersion: "v2", PythonVersion: "3.11", Ports: []string{p}}
			if err := c.Validate(); err != nil {
				t.Errorf("Validate() unexpected error for port %q: %v", p, err)
			}
		}
		invalid := []string{"0", "65536", "-1", "80/sctp", "80/", "abc", "80/tcp/extra", ""}
		for _, p := range invalid {
			c := &Config{ApiVersion: "v2", PythonVersion: "3.11", Ports: []string{p}}
			if err := c.Validate(); err == nil {
				t.Errorf("Validate() expected error for port %q, got nil", p)
			}
		}
	})

	t.Run("v2 annotations", func(t *testing.T) {
		c := &Config{
			ApiVersion:    "v2",
			PythonVersion: "3.11",
			Annotations:   map[string]string{"org.opencontainers.image.title": "demo"},
		}
		if err := c.Validate(); err != nil {
			t.Errorf("Validate() unexpected error for annotations: %v", err)
		}
	})

	t.Run("v2 fields rejected in v1", func(t *testing.T) {
		v1Cases := []struct {
			name string
			cfg  *Config
		}{
			{"flavour", &Config{ApiVersion: "v1", PythonVersion: "3.11", Flavour: "slim"}},
			{"package-manager uv", &Config{ApiVersion: "v1", PythonVersion: "3.11", PackageManager: "uv"}},
			{"package-manager pip", &Config{ApiVersion: "v1", PythonVersion: "3.11", PackageManager: "pip"}},
			{"runtime-deps", &Config{ApiVersion: "v1", PythonVersion: "3.11", RuntimeDeps: []string{"curl"}}},
			{"ports", &Config{ApiVersion: "v1", PythonVersion: "3.11", Ports: []string{"8080"}}},
			{"annotations", &Config{ApiVersion: "v1", PythonVersion: "3.11", Annotations: map[string]string{"k": "v"}}},
		}
		for _, tc := range v1Cases {
			t.Run(tc.name, func(t *testing.T) {
				if err := tc.cfg.Validate(); err == nil {
					t.Errorf("Validate() expected error for v2 field %s under v1, got nil", tc.name)
				}
			})
		}
	})
}

func TestResolvedPackageManager(t *testing.T) {
	tests := []struct {
		name               string
		cfg                *Config
		hasUVLockInContext bool
		want               string
	}{
		{
			name:               "explicit pip overrides uv.lock in deps and context",
			cfg:                &Config{PackageManager: "pip", PipDependencies: []string{"./uv.lock"}},
			hasUVLockInContext: true,
			want:               "pip",
		},
		{
			name:               "explicit uv without lockfile",
			cfg:                &Config{PackageManager: "uv"},
			hasUVLockInContext: false,
			want:               "uv",
		},
		{
			name:               "omitted with uv.lock in context",
			cfg:                &Config{},
			hasUVLockInContext: true,
			want:               "uv",
		},
		{
			name:               "omitted with ./uv.lock in pip deps",
			cfg:                &Config{PipDependencies: []string{"./uv.lock"}},
			hasUVLockInContext: false,
			want:               "uv",
		},
		{
			name:               "omitted with subdir uv.lock in pip deps",
			cfg:                &Config{PipDependencies: []string{"./sub/uv.lock"}},
			hasUVLockInContext: false,
			want:               "uv",
		},
		{
			name:               "omitted with bare uv.lock in pip deps",
			cfg:                &Config{PipDependencies: []string{"uv.lock"}},
			hasUVLockInContext: false,
			want:               "uv",
		},
		{
			name:               "omitted with non-matching lockfile name",
			cfg:                &Config{PipDependencies: []string{"./my-uv.lock"}},
			hasUVLockInContext: false,
			want:               "pip",
		},
		{
			name:               "omitted with no lockfile defaults to pip",
			cfg:                &Config{PipDependencies: []string{"./requirements.txt"}},
			hasUVLockInContext: false,
			want:               "pip",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.cfg.ResolvedPackageManager(tt.hasUVLockInContext); got != tt.want {
				t.Errorf("ResolvedPackageManager(%v) = %q, want %q", tt.hasUVLockInContext, got, tt.want)
			}
		})
	}
}

func TestMaskedDependencies(t *testing.T) {
	c := &Config{
		PipDependencies: []string{
			"numpy==1.22",
			"http://user:pass@example.com/pkg.whl",
			"https://token@example.com/pkg.tar.gz",
			"https://token:${secret.whl_token}@company.org/simple/pkg.whl",
			"https://${secret.whl_token}@company.org/simple/pkg2.whl",
			"https://company.org/simple/pkg3.whl?token=${secret.q_token}",
			"https://user:pass@${build-arg.PKG_HOST}/pkg4.whl",
			"https://example.com/noauth.whl",
			"git+http://user:secret@github.com/org/repo.git",
			"git+https://user:secret@github.com/org/repo.git@dev",
			"git+https://oauth2:${secret.git_token}@github.com/org/private.git@main",
			"git+https://github.com/org/public.git",
			"git+ssh://git@github.com/org/private.git",
			"./requirements.txt",
		},
	}

	orig := append([]string(nil), c.PipDependencies...)
	got := c.MaskedDependencies()
	want := []string{
		"numpy==1.22",
		"http://example.com/pkg.whl",
		"https://example.com/pkg.tar.gz",
		"https://company.org/simple/pkg.whl",
		"https://company.org/simple/pkg2.whl",
		"https://company.org/simple/pkg3.whl?token=",
		"https://${build-arg.PKG_HOST}/pkg4.whl",
		"https://example.com/noauth.whl",
		"git+http://github.com/org/repo.git",
		"git+https://github.com/org/repo.git@dev",
		"git+https://github.com/org/private.git@main",
		"git+https://github.com/org/public.git",
		"git+ssh://git@github.com/org/private.git",
		"./requirements.txt",
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("MaskedDependencies() =\n  %v\nwant:\n  %v", got, want)
	}
	if !reflect.DeepEqual(c.PipDependencies, orig) {
		t.Errorf("MaskedDependencies() mutated PipDependencies:\n  got:  %v\n  want: %v", c.PipDependencies, orig)
	}

	// Nil slice returns nil
	if gotNil := (&Config{}).MaskedDependencies(); gotNil != nil {
		t.Errorf("MaskedDependencies() on nil = %v, want nil", gotNil)
	}

	// Malformed URL does not panic/fatal
	malformed := &Config{PipDependencies: []string{"http://[::1"}}
	if gotMalformed := malformed.MaskedDependencies(); !reflect.DeepEqual(gotMalformed, []string{"http://[::1"}) {
		t.Errorf("MaskedDependencies() on malformed URL = %v, want [http://[::1]", gotMalformed)
	}
}

func TestDependencyMethods(t *testing.T) {
	c := &Config{
		PipDependencies: []string{
			"numpy==1.22",
			"slycot",
			"git+http://github.com/org/a.git",
			"git+https://github.com/org/b.git@dev",
			"git+https://github.com/org/b.git@dev", // duplicate to verify RemoveDuplicate in HttpDependencies
			"git+ssh://git@github.com/org/c.git",
			"./requirements.txt",
			"./local-pkg",
			"https://example.com/wheel.whl",
		},
	}

	t.Run("HttpDependencies", func(t *testing.T) {
		got := c.HttpDependencies()
		sort.Strings(got)
		want := []string{
			"git+http://github.com/org/a.git",
			"git+https://github.com/org/b.git@dev",
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("HttpDependencies() = %v, want %v", got, want)
		}
	})

	t.Run("SshDependencies", func(t *testing.T) {
		got := c.SshDependencies()
		want := []string{"git+ssh://git@github.com/org/c.git"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("SshDependencies() = %v, want %v", got, want)
		}
	})

	t.Run("LocalDependencies", func(t *testing.T) {
		got := c.LocalDependencies()
		want := []string{"./requirements.txt", "./local-pkg"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("LocalDependencies() = %v, want %v", got, want)
		}
	})

	t.Run("PyPiDependencies", func(t *testing.T) {
		got := c.PyPiDependencies()
		want := []string{"numpy==1.22", "slycot", "https://example.com/wheel.whl"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("PyPiDependencies() = %v, want %v", got, want)
		}
	})

	t.Run("empty dependencies", func(t *testing.T) {
		empty := &Config{PythonVersion: "3.11"}
		if got := empty.HttpDependencies(); len(got) != 0 {
			t.Errorf("HttpDependencies() = %v, want empty", got)
		}
		if got := empty.SshDependencies(); len(got) != 0 {
			t.Errorf("SshDependencies() = %v, want empty", got)
		}
		if got := empty.LocalDependencies(); len(got) != 0 {
			t.Errorf("LocalDependencies() = %v, want empty", got)
		}
		if got := empty.PyPiDependencies(); len(got) != 0 {
			t.Errorf("PyPiDependencies() = %v, want empty", got)
		}
	})
}

func TestExampleMopyfiles(t *testing.T) {
	files, err := filepath.Glob("../../example/*/Mopyfile.yaml")
	if err != nil {
		t.Fatalf("Glob() error: %v", err)
	}
	if len(files) < 4 {
		t.Fatalf("expected at least 4 example Mopyfile.yaml files, found %d: %v", len(files), files)
	}

	seen := make(map[string]*Config)
	for _, f := range files {
		exampleName := filepath.Base(filepath.Dir(f))
		t.Run(exampleName, func(t *testing.T) {
			cfg, err := NewFromFilename(f)
			if err != nil {
				t.Fatalf("NewFromFilename(%q) failed: %v", f, err)
			}
			if cfg.PythonVersion == "" {
				t.Errorf("example %q has empty PythonVersion", exampleName)
			}
			seen[exampleName] = cfg
		})
	}

	if full, ok := seen["full"]; ok {
		if full.ApiVersion != "v1" {
			t.Errorf("full.ApiVersion = %q, want v1", full.ApiVersion)
		}
		if full.Project != "./my-python-app/" {
			t.Errorf("full.Project = %q, want ./my-python-app/", full.Project)
		}
		if len(full.LocalDependencies()) != 1 || full.LocalDependencies()[0] != "./requirements.txt" {
			t.Errorf("full.LocalDependencies() = %v, want [./requirements.txt]", full.LocalDependencies())
		}
		if len(full.SshDependencies()) != 1 {
			t.Errorf("full.SshDependencies() = %v, want 1 entry", full.SshDependencies())
		}
		if len(full.HttpDependencies()) != 1 {
			t.Errorf("full.HttpDependencies() = %v, want 1 entry", full.HttpDependencies())
		}
		if len(full.PyPiDependencies()) != 2 {
			t.Errorf("full.PyPiDependencies() = %v, want 2 entries", full.PyPiDependencies())
		}
	}

	if hw, ok := seen["hello-world"]; ok {
		if hw.Project != "./main.py" {
			t.Errorf("hello-world.Project = %q, want ./main.py", hw.Project)
		}
	}
}
