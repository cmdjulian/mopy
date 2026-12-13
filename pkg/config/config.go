package config

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/pkg/errors"
	"gitlab.com/cmdjulian/mopy/pkg/utils"
	"gopkg.in/yaml.v3"
)

var (
	httpPattern          = regexp.MustCompile(`^http(s)?://`)
	gitHttpPattern       = regexp.MustCompile(`^git\+http(s)?://`)
	pythonVersionPattern = regexp.MustCompile(`^[2-9](\.\d{1,2})?(\.\d{1,2})?$`)
	userPartPattern      = regexp.MustCompile(`^(\d+|[a-z_][a-z0-9_-]*\$?)$`)

	validFlavours = map[string]struct{}{
		"distroless": {},
		"debian":     {},
		"slim":       {},
		"ubuntu":     {},
		"alpine":     {},
	}

	validPackageManagers = map[string]struct{}{
		"pip": {},
		"uv":  {},
	}
)

// NewFromFilename returns a new config from a filename.
func NewFromFilename(filename string) (*Config, error) {
	f, err := os.Open(filename)
	if err != nil {
		return nil, errors.Wrap(err, "opening file")
	}
	defer func() { _ = f.Close() }()
	contents, err := io.ReadAll(f)
	if err != nil {
		return nil, errors.Wrap(err, "reading config file")
	}

	return NewFromBytes(contents)
}

// NewFromBytes unmarshals YAML bytes into a Config, applies defaults, and validates it.
func NewFromBytes(b []byte) (*Config, error) {
	c := &Config{}
	if err := yaml.Unmarshal(b, c); err != nil {
		return nil, errors.Wrap(err, "unmarshal config")
	}

	c.ApplyDefaults()
	return c, c.Validate()
}

// Config represents a Mopyfile configuration.
type Config struct {
	ApiVersion      string            `default:"v1" yaml:"apiVersion"`
	PythonVersion   string            `yaml:"python"`
	Apt             []string          `yaml:"build-deps"`
	Envs            map[string]string `yaml:"envs"`
	Indices         []Index           `yaml:"indices"`
	PipDependencies []string          `yaml:"pip"`
	Project         string            `yaml:"project"`
	Labels          map[string]string `yaml:"labels"`
	Sbom            *bool             `default:"true" yaml:"sbom"`

	// v2 fields
	Flavour        string   `default:"distroless" yaml:"flavour"`
	PackageManager string   `default:"pip" yaml:"package-manager"`
	RuntimeDeps    []string `yaml:"runtime-deps"`
	User           string   `yaml:"user"`
	Ports          []string `yaml:"ports"`
	Workdir        string   `yaml:"workdir"`
	Entrypoint     []string `yaml:"entrypoint"`
	Cmd            []string `yaml:"cmd"`
	Secrets        []Secret `yaml:"secrets"`
}

// Index represents a custom PyPI package index.
type Index struct {
	Url            string `yaml:"url"`
	Username       string `yaml:"username"`
	Password       string `yaml:"password"`
	PasswordSecret string `yaml:"password-secret"`
	Trust          bool   `default:"false" yaml:"trust"`
}

// Secret represents a BuildKit secret mount configuration.
type Secret struct {
	ID     string `yaml:"id"`
	Target string `yaml:"target"`
	Env    string `yaml:"env"`
}

// ApplyDefaults populates default values for unset Config fields.
func (c *Config) ApplyDefaults() {
	if c.ApiVersion == "" {
		c.ApiVersion = "v1"
	}
	if c.Sbom == nil {
		sbom := true
		c.Sbom = &sbom
	}
	if c.Flavour == "" {
		c.Flavour = "distroless"
	}
	if c.PackageManager == "" {
		c.PackageManager = "pip"
	}
}

// Validate checks that the Config is structurally and semantically valid.
func (c *Config) Validate() error {
	if c.ApiVersion != "" && c.ApiVersion != "v1" && c.ApiVersion != "v2" {
		return fmt.Errorf("unknown version %s. Known versions: 'v1', 'v2'", c.ApiVersion)
	}

	if c.PythonVersion == "" {
		return errors.New("empty is not a valid Python Version")
	}
	if !pythonVersionPattern.MatchString(c.PythonVersion) {
		return fmt.Errorf("%s is not a valid Python Version", c.PythonVersion)
	}

	invalidPaths := c.dependenciesFilteredByPrefix("/")
	if len(invalidPaths) > 0 {
		return fmt.Errorf("local paths can only be relative, found: %s", strings.Join(invalidPaths, ", "))
	}

	if err := c.validateDependencyURLs(); err != nil {
		return err
	}

	if err := c.validateIndices(); err != nil {
		return err
	}

	if c.Project != "" {
		if strings.HasPrefix(c.Project, "/") {
			return fmt.Errorf("project path can't be absolute, has to be relative, found: %s", c.Project)
		}
		if !strings.HasPrefix(c.Project, "./") {
			c.Project = "./" + c.Project
		}
	}

	return c.validateV2Fields()
}

func (c *Config) validateDependencyURLs() error {
	for _, dep := range c.PipDependencies {
		raw := ""
		switch {
		case httpPattern.MatchString(dep):
			raw = dep
		case gitHttpPattern.MatchString(dep):
			raw = dep[4:]
		default:
			continue
		}

		u, err := url.Parse(raw)
		if err != nil || u.Host == "" {
			return fmt.Errorf("invalid dependency URL %q", dep)
		}
	}
	return nil
}

func (c *Config) validateIndices() error {
	for i, idx := range c.Indices {
		if strings.TrimSpace(idx.Url) == "" {
			return fmt.Errorf("index[%d]: url cannot be empty", i)
		}
		u, err := url.Parse(idx.Url)
		if err != nil || u.Scheme == "" || u.Host == "" {
			return fmt.Errorf("index[%d]: invalid url %q", i, idx.Url)
		}
	}
	return nil
}

func (c *Config) validateV2Fields() error {
	if c.Flavour != "" {
		if _, ok := validFlavours[c.Flavour]; !ok {
			return fmt.Errorf("invalid flavour %q: must be one of distroless, debian, slim, ubuntu, alpine", c.Flavour)
		}
	}

	if c.PackageManager != "" {
		if _, ok := validPackageManagers[c.PackageManager]; !ok {
			return fmt.Errorf("invalid package-manager %q: must be one of pip, uv", c.PackageManager)
		}
	}

	if c.ApiVersion != "v2" {
		return c.rejectV2OnlyFields()
	}

	if len(c.RuntimeDeps) > 0 {
		if c.Flavour == "" || c.Flavour == "distroless" {
			return errors.New("runtime-deps cannot be used with distroless flavour")
		}
		for _, dep := range c.RuntimeDeps {
			if strings.TrimSpace(dep) == "" {
				return errors.New("runtime-deps entries cannot be empty")
			}
		}
	}

	if c.User != "" {
		if err := validateUser(c.User); err != nil {
			return err
		}
	}

	for _, p := range c.Ports {
		if err := validatePort(p); err != nil {
			return err
		}
	}

	for i, s := range c.Secrets {
		if strings.TrimSpace(s.ID) == "" {
			return fmt.Errorf("secrets[%d]: id cannot be empty", i)
		}
		if strings.ContainsAny(s.ID, " \t\n\r,") {
			return fmt.Errorf("secrets[%d]: id %q cannot contain whitespace or commas", i, s.ID)
		}
	}

	return nil
}

func (c *Config) rejectV2OnlyFields() error {
	switch {
	case c.Flavour != "" && c.Flavour != "distroless":
		return fmt.Errorf("flavour %q requires apiVersion: v2", c.Flavour)
	case c.PackageManager != "" && c.PackageManager != "pip":
		return fmt.Errorf("package-manager %q requires apiVersion: v2", c.PackageManager)
	case len(c.RuntimeDeps) > 0:
		return errors.New("runtime-deps requires apiVersion: v2")
	case c.User != "":
		return errors.New("user requires apiVersion: v2")
	case len(c.Ports) > 0:
		return errors.New("ports requires apiVersion: v2")
	case c.Workdir != "":
		return errors.New("workdir requires apiVersion: v2")
	case len(c.Entrypoint) > 0:
		return errors.New("entrypoint requires apiVersion: v2")
	case len(c.Cmd) > 0:
		return errors.New("cmd requires apiVersion: v2")
	case len(c.Secrets) > 0:
		return errors.New("secrets requires apiVersion: v2")
	}

	for i, idx := range c.Indices {
		if idx.PasswordSecret != "" {
			return fmt.Errorf("indices[%d].password-secret requires apiVersion: v2", i)
		}
	}
	return nil
}

func validateUser(user string) error {
	if strings.ContainsAny(user, " \t\n\r") {
		return fmt.Errorf("invalid user %q: cannot contain whitespace", user)
	}
	uid, gid, hasColon := strings.Cut(user, ":")
	if !userPartPattern.MatchString(uid) {
		return fmt.Errorf("invalid user %q", user)
	}
	if hasColon && !userPartPattern.MatchString(gid) {
		return fmt.Errorf("invalid user %q", user)
	}
	return nil
}

func validatePort(portSpec string) error {
	portStr, proto, hasProto := strings.Cut(portSpec, "/")
	if hasProto && proto != "tcp" && proto != "udp" {
		return fmt.Errorf("invalid port %q: protocol must be tcp or udp", portSpec)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("invalid port %q: port must be between 1 and 65535", portSpec)
	}
	return nil
}

// MaskedDependencies returns a copy of PipDependencies with HTTP(S) credentials stripped.
func (c *Config) MaskedDependencies() []string {
	if c.PipDependencies == nil {
		return nil
	}

	dependencies := make([]string, len(c.PipDependencies))
	copy(dependencies, c.PipDependencies)

	for i, dependency := range dependencies {
		switch {
		case httpPattern.MatchString(dependency):
			ref, err := url.Parse(dependency)
			if err != nil {
				continue
			}
			ref.User = nil
			dependencies[i] = ref.String()

		case gitHttpPattern.MatchString(dependency):
			ref, err := url.Parse(dependency[4:])
			if err != nil {
				continue
			}
			ref.User = nil
			dependencies[i] = "git+" + ref.String()
		}
	}

	return dependencies
}

func (c *Config) PyPiDependencies() []string {
	local := c.LocalDependencies()
	ssh := c.SshDependencies()
	http := c.HttpDependencies()
	combined := append(append(http, ssh...), local...)

	return utils.Difference(combined, c.PipDependencies)
}

func (c *Config) HttpDependencies() []string {
	http := c.dependenciesFilteredByPrefix("git+http://")
	https := c.dependenciesFilteredByPrefix("git+https://")
	combined := append(http, https...)

	return utils.RemoveDuplicate(combined)
}

func (c *Config) SshDependencies() []string {
	return c.dependenciesFilteredByPrefix("git+ssh://")
}

func (c *Config) LocalDependencies() []string {
	return c.dependenciesFilteredByPrefix("./")
}

func (c *Config) dependenciesFilteredByPrefix(filter string) []string {
	var filtered []string

	for i := range c.PipDependencies {
		if strings.HasPrefix(c.PipDependencies[i], filter) {
			filtered = append(filtered, c.PipDependencies[i])
		}
	}

	return filtered
}
