// Package config provides flag, environment variable and configuration file
// handling for prominv.
package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sync"

	"gopkg.in/yaml.v3"
)

const (
	defaultQuery  = `up{job="node"}`
	defaultConfig = "/etc/prominv/config.yml"

	envConfig = "PROMINVCFG"
	envQuery  = "PROMINVQUERY"
	envURL    = "PROMINVURL"
)

// ErrNoPromURL is returned when no Prometheus URL is set by flag, environment or file.
var ErrNoPromURL = errors.New("prometheus API URL has not been defined")

// Config holds the runtime configuration.
type Config struct {
	Query  string `yaml:"promql_query"`
	URL    string `yaml:"prometheus_url"`
	Labels struct {
		Delete  []string `yaml:"delete"`
		GroupBy []string `yaml:"group_by"`
	} `yaml:"labels"`
}

var (
	flags struct {
		config string
		query  string
		url    string
		list   bool
	}
	parseOnce sync.Once
)

// parseFlags registers and parses the command line flags exactly once.
// Every accessor calls it, so callers don't need to care about ordering.
func parseFlags() {
	parseOnce.Do(func() {
		flag.StringVar(&flags.config, "config", "", "Config file")
		flag.StringVar(&flags.query, "query", "", "The PromQL query to be executed")
		flag.StringVar(&flags.url, "url", "", `A URL for the Prometheus API. Something like "https://prometheus.myorg:9090".`)
		flag.BoolVar(&flags.list, "list", false, "Produce a full inventory to stdout")
		flag.Parse()
	})
}

// DoList reports whether the -list flag was given.
func DoList() bool {
	parseFlags()
	return flags.list
}

// firstNonEmpty returns the first non-empty string, or "" if there is none.
func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// GetConfigFilename returns the config file path.
// Priority: 1) -config flag, 2) PROMINVCFG environment variable, 3) default.
func GetConfigFilename() string {
	parseFlags()
	return firstNonEmpty(flags.config, os.Getenv(envConfig), defaultConfig)
}

// loadFile decodes the YAML file into cfg. A missing or empty file is not an error.
func loadFile(name string, cfg *Config) error {
	f, err := os.Open(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()

	if err := yaml.NewDecoder(f).Decode(cfg); err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("decoding %s: %w", name, err)
	}
	return nil
}

// ParseConfig reads the YAML config file (if present) and applies overrides.
// Priority for each setting: 1) flag, 2) environment variable, 3) file, 4) default.
func ParseConfig(fileName string) (*Config, error) {
	parseFlags()

	cfg := new(Config)
	if err := loadFile(fileName, cfg); err != nil {
		return nil, err
	}

	cfg.Query = firstNonEmpty(flags.query, os.Getenv(envQuery), cfg.Query, defaultQuery)
	cfg.URL = firstNonEmpty(flags.url, os.Getenv(envURL), cfg.URL)
	if len(cfg.Labels.Delete) == 0 {
		cfg.Labels.Delete = []string{"__name__", "instance"}
	}

	if cfg.URL == "" {
		return nil, ErrNoPromURL
	}
	return cfg, nil
}

// WriteConfig writes the config to filename as YAML.
func (c *Config) WriteConfig(filename string) error {
	data, err := yaml.Marshal(c)
	if err != nil {
		return err
	}
	return os.WriteFile(filename, data, 0o640)
}
