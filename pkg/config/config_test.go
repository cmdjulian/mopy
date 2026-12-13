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
		if cfg.ApiVersion != "" {
			t.Errorf("ApiVersion = %q, want empty", cfg.ApiVersion)
		}
		if cfg.Project != "" {
			t.Errorf("Project = %q, want empty", cfg.Project)
		}
		if cfg.Sbom != nil {
			t.Errorf("Sbom = %v, want nil", *cfg.Sbom)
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
		valid := []string{"", "v1"}
		for _, v := range valid {
			c := &Config{ApiVersion: v, PythonVersion: "3.11"}
			if err := c.Validate(); err != nil {
				t.Errorf("Validate() with ApiVersion=%q unexpected error: %v", v, err)
			}
		}

		invalid := []string{"v2", "1", "V1", "beta"}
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
}

func TestMaskedDependencies(t *testing.T) {
	c := &Config{
		PipDependencies: []string{
			"numpy==1.22",
			"http://user:pass@example.com/pkg.whl",
			"https://token@example.com/pkg.tar.gz",
			"https://example.com/noauth.whl",
			"git+http://user:secret@github.com/org/repo.git",
			"git+https://user:secret@github.com/org/repo.git@dev",
			"git+https://github.com/org/public.git",
			"git+ssh://git@github.com/org/private.git",
			"./requirements.txt",
		},
	}

	got := c.MaskedDependencies()
	want := []string{
		"numpy==1.22",
		"http://example.com/pkg.whl",
		"https://example.com/pkg.tar.gz",
		"https://example.com/noauth.whl",
		"git+http://github.com/org/repo.git",
		"git+https://github.com/org/repo.git@dev",
		"git+https://github.com/org/public.git",
		"git+ssh://git@github.com/org/private.git",
		"./requirements.txt",
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("MaskedDependencies() =\n  %v\nwant:\n  %v", got, want)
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
