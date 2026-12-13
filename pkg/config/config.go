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
	httpPattern              = regexp.MustCompile(`^http(s)?://`)
	gitHttpPattern           = regexp.MustCompile(`^git\+http(s)?://`)
	pythonVersionPattern     = regexp.MustCompile(`^[2-9](\.\d{1,2})?(\.\d{1,2})?$`)
	secretPlaceholderPattern = regexp.MustCompile(`\$\{secret\.[^}]+\}`)
	placeholderPattern       = regexp.MustCompile(`\$\{[^}]+\}`)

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
	Flavour        string            `default:"distroless" yaml:"flavour"`
	PackageManager string            `yaml:"package-manager"`
	RuntimeDeps    []string          `yaml:"runtime-deps"`
	Ports          []string          `yaml:"ports"`
	Annotations    map[string]string `yaml:"annotations"`
}

// Index represents a custom PyPI package index.
type Index struct {
	Url      string `yaml:"url"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
	Trust    bool   `default:"false" yaml:"trust"`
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

		sanitized := placeholderPattern.ReplaceAllString(raw, "placeholder")
		u, err := url.Parse(sanitized)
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
		sanitized := placeholderPattern.ReplaceAllString(idx.Url, "placeholder")
		u, err := url.Parse(sanitized)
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

	for _, p := range c.Ports {
		if err := validatePort(p); err != nil {
			return err
		}
	}

	return nil
}

func (c *Config) rejectV2OnlyFields() error {
	switch {
	case c.Flavour != "" && c.Flavour != "distroless":
		return fmt.Errorf("flavour %q requires apiVersion: v2", c.Flavour)
	case c.PackageManager != "":
		return fmt.Errorf("package-manager %q requires apiVersion: v2", c.PackageManager)
	case len(c.RuntimeDeps) > 0:
		return errors.New("runtime-deps requires apiVersion: v2")
	case len(c.Ports) > 0:
		return errors.New("ports requires apiVersion: v2")
	case len(c.Annotations) > 0:
		return errors.New("annotations requires apiVersion: v2")
	}

	return nil
}

// ResolvedPackageManager returns the effective Python package manager using the
// precedence: explicit PackageManager -> "uv" if uv.lock is in PipDependencies
// or hasUVLockInContext -> "pip".
func (c *Config) ResolvedPackageManager(hasUVLockInContext bool) string {
	if c.PackageManager != "" {
		return c.PackageManager
	}
	if hasUVLockInContext {
		return "uv"
	}
	for _, dep := range c.PipDependencies {
		trimmed := strings.TrimSpace(dep)
		if trimmed == "uv.lock" || strings.HasSuffix(trimmed, "/uv.lock") {
			return "uv"
		}
	}
	return "pip"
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

// MaskedDependencies returns a copy of PipDependencies with HTTP(S) credentials and ${secret.<ID>} placeholders stripped.
func (c *Config) MaskedDependencies() []string {
	if c.PipDependencies == nil {
		return nil
	}

	dependencies := make([]string, len(c.PipDependencies))
	copy(dependencies, c.PipDependencies)

	for i, dependency := range dependencies {
		switch {
		case httpPattern.MatchString(dependency):
			dependencies[i] = stripURLCredentials(dependency)
		case gitHttpPattern.MatchString(dependency):
			dependencies[i] = "git+" + stripURLCredentials(dependency[4:])
		}
	}

	return dependencies
}

func stripURLCredentials(raw string) string {
	cleaned := secretPlaceholderPattern.ReplaceAllString(raw, "")
	var placeholders []string
	sanitized := placeholderPattern.ReplaceAllStringFunc(cleaned, func(m string) string {
		token := fmt.Sprintf("mopyplaceholder%d", len(placeholders))
		placeholders = append(placeholders, m)
		return token
	})
	ref, err := url.Parse(sanitized)
	if err != nil {
		return cleaned
	}
	ref.User = nil
	out := ref.String()
	for i, orig := range placeholders {
		out = strings.ReplaceAll(out, fmt.Sprintf("mopyplaceholder%d", i), orig)
	}
	return out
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
