package config

import (
	"errors"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// resetState gives the test a pristine flag set, os.Args and environment, and
// re-arms parseFlags (which is guarded by sync.Once) so each test starts clean.
// Because it uses t.Setenv, tests calling it must not use t.Parallel.
func resetState(t *testing.T, args ...string) {
	t.Helper()

	origCommandLine, origArgs := flag.CommandLine, os.Args
	t.Cleanup(func() {
		flag.CommandLine = origCommandLine
		os.Args = origArgs
		flags.config, flags.query, flags.url, flags.list = "", "", "", false
		parseOnce = sync.Once{}
	})

	flag.CommandLine = flag.NewFlagSet("prominv-test", flag.ContinueOnError)
	os.Args = append([]string{"prominv"}, args...)
	flags.config, flags.query, flags.url, flags.list = "", "", "", false
	parseOnce = sync.Once{}

	// Empty values are treated the same as unset by firstNonEmpty.
	t.Setenv(envConfig, "")
	t.Setenv(envQuery, "")
	t.Setenv(envURL, "")
}

func writeFile(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.yml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatalf("writing temp config: %v", err)
	}
	return p
}

func newConfig(query, url string, del, groupBy []string) *Config {
	c := &Config{Query: query, URL: url}
	c.Labels.Delete = del
	c.Labels.GroupBy = groupBy
	return c
}

func TestFirstNonEmpty(t *testing.T) {
	tests := []struct {
		name   string
		values []string
		want   string
	}{
		{"no values", nil, ""},
		{"all empty", []string{"", "", ""}, ""},
		{"first wins", []string{"a", "b", "c"}, "a"},
		{"skips leading empties", []string{"", "", "c"}, "c"},
		{"middle value", []string{"", "b", "c"}, "b"},
		{"whitespace is not empty", []string{" ", "b"}, " "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := firstNonEmpty(tt.values...); got != tt.want {
				t.Errorf("firstNonEmpty(%q) = %q, want %q", tt.values, got, tt.want)
			}
		})
	}
}

func TestDoList(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want bool
	}{
		{"not given", nil, false},
		{"given", []string{"-list"}, true},
		{"explicit true", []string{"-list=true"}, true},
		{"explicit false", []string{"-list=false"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resetState(t, tt.args...)
			if got := DoList(); got != tt.want {
				t.Errorf("DoList() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestGetConfigFilename(t *testing.T) {
	tests := []struct {
		name string
		args []string
		env  string
		want string
	}{
		{"default", nil, "", defaultConfig},
		{"env overrides default", nil, "/env/config.yml", "/env/config.yml"},
		{"flag overrides default", []string{"-config", "/flag/config.yml"}, "", "/flag/config.yml"},
		{"flag overrides env", []string{"-config", "/flag/config.yml"}, "/env/config.yml", "/flag/config.yml"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resetState(t, tt.args...)
			if tt.env != "" {
				t.Setenv(envConfig, tt.env)
			}
			if got := GetConfigFilename(); got != tt.want {
				t.Errorf("GetConfigFilename() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestParseFlagsIsIdempotent(t *testing.T) {
	resetState(t, "-list", "-url", "http://example:9090")

	// Several accessors in a row would panic on flag redefinition if the
	// sync.Once guard were missing.
	for i := 0; i < 3; i++ {
		if !DoList() {
			t.Fatalf("call %d: DoList() = false, want true", i)
		}
		_ = GetConfigFilename()
	}
	if flags.url != "http://example:9090" {
		t.Errorf("flags.url = %q, want %q", flags.url, "http://example:9090")
	}
}

func TestLoadFile(t *testing.T) {
	t.Run("missing file is not an error", func(t *testing.T) {
		cfg := new(Config)
		err := loadFile(filepath.Join(t.TempDir(), "nope.yml"), cfg)
		if err != nil {
			t.Fatalf("loadFile() error = %v, want nil", err)
		}
		if !reflect.DeepEqual(cfg, new(Config)) {
			t.Errorf("cfg modified for missing file: %+v", cfg)
		}
	})

	t.Run("empty and comment-only files are not errors", func(t *testing.T) {
		for name, content := range map[string]string{
			"empty":        "",
			"comment only": "# nothing here\n",
		} {
			t.Run(name, func(t *testing.T) {
				cfg := new(Config)
				if err := loadFile(writeFile(t, content), cfg); err != nil {
					t.Fatalf("loadFile() error = %v, want nil", err)
				}
				if !reflect.DeepEqual(cfg, new(Config)) {
					t.Errorf("cfg modified: %+v", cfg)
				}
			})
		}
	})

	t.Run("valid file", func(t *testing.T) {
		p := writeFile(t, `
promql_query: 'up{job="web"}'
prometheus_url: https://prom.example:9090
labels:
  delete: [foo, bar]
  group_by: [env, region]
`)
		cfg := new(Config)
		if err := loadFile(p, cfg); err != nil {
			t.Fatalf("loadFile() error = %v", err)
		}
		want := newConfig(`up{job="web"}`, "https://prom.example:9090",
			[]string{"foo", "bar"}, []string{"env", "region"})
		if !reflect.DeepEqual(cfg, want) {
			t.Errorf("loadFile() = %+v, want %+v", cfg, want)
		}
	})

	t.Run("invalid yaml wraps error with filename", func(t *testing.T) {
		p := writeFile(t, "promql_query: [unterminated\n")
		err := loadFile(p, new(Config))
		if err == nil {
			t.Fatal("loadFile() error = nil, want error")
		}
		if !strings.Contains(err.Error(), p) {
			t.Errorf("error %q does not mention file name %q", err, p)
		}
		if errors.Unwrap(err) == nil {
			t.Errorf("error %q is not wrapped", err)
		}
	})

	t.Run("wrong type is an error", func(t *testing.T) {
		p := writeFile(t, "labels:\n  delete: not-a-list\n")
		if err := loadFile(p, new(Config)); err == nil {
			t.Fatal("loadFile() error = nil, want error")
		}
	})
}

func TestParseConfig(t *testing.T) {
	const fileYAML = `
promql_query: 'up{job="file"}'
prometheus_url: http://file:9090
labels:
  delete: [file_del]
  group_by: [file_group]
`
	defaultDelete := []string{"__name__", "instance"}

	tests := []struct {
		name    string
		file    string // empty means "no file on disk"
		args    []string
		env     map[string]string
		want    *Config
		wantErr error
	}{
		{
			name:    "nothing set returns ErrNoPromURL",
			wantErr: ErrNoPromURL,
		},
		{
			name:    "file without URL returns ErrNoPromURL",
			file:    "promql_query: foo\n",
			wantErr: ErrNoPromURL,
		},
		{
			name: "URL from env only, defaults elsewhere",
			env:  map[string]string{envURL: "http://env:9090"},
			want: newConfig(defaultQuery, "http://env:9090", defaultDelete, nil),
		},
		{
			name: "URL from flag only, defaults elsewhere",
			args: []string{"-url", "http://flag:9090"},
			want: newConfig(defaultQuery, "http://flag:9090", defaultDelete, nil),
		},
		{
			name: "everything from file",
			file: fileYAML,
			want: newConfig(`up{job="file"}`, "http://file:9090",
				[]string{"file_del"}, []string{"file_group"}),
		},
		{
			name: "env overrides file",
			file: fileYAML,
			env: map[string]string{
				envQuery: "env_query",
				envURL:   "http://env:9090",
			},
			want: newConfig("env_query", "http://env:9090",
				[]string{"file_del"}, []string{"file_group"}),
		},
		{
			name: "flag overrides env and file",
			file: fileYAML,
			args: []string{"-query", "flag_query", "-url", "http://flag:9090"},
			env: map[string]string{
				envQuery: "env_query",
				envURL:   "http://env:9090",
			},
			want: newConfig("flag_query", "http://flag:9090",
				[]string{"file_del"}, []string{"file_group"}),
		},
		{
			name: "settings resolve independently",
			file: fileYAML,
			args: []string{"-query", "flag_query"},
			env:  map[string]string{envURL: "http://env:9090"},
			want: newConfig("flag_query", "http://env:9090",
				[]string{"file_del"}, []string{"file_group"}),
		},
		{
			name: "default delete labels applied when file has none",
			file: "prometheus_url: http://file:9090\nlabels:\n  group_by: [a]\n",
			want: newConfig(defaultQuery, "http://file:9090", defaultDelete, []string{"a"}),
		},
		{
			name: "empty delete list in file falls back to default",
			file: "prometheus_url: http://file:9090\nlabels:\n  delete: []\n",
			want: newConfig(defaultQuery, "http://file:9090", defaultDelete, nil),
		},
		{
			name:    "invalid yaml is an error",
			file:    "prometheus_url: [oops\n",
			env:     map[string]string{envURL: "http://env:9090"},
			wantErr: errAny,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resetState(t, tt.args...)
			for k, v := range tt.env {
				t.Setenv(k, v)
			}

			path := filepath.Join(t.TempDir(), "missing.yml")
			if tt.file != "" {
				path = writeFile(t, tt.file)
			}

			got, err := ParseConfig(path)

			switch {
			case tt.wantErr == errAny:
				if err == nil {
					t.Fatal("ParseConfig() error = nil, want error")
				}
				if errors.Is(err, ErrNoPromURL) {
					t.Fatalf("ParseConfig() error = %v, want a decoding error", err)
				}
				if got != nil {
					t.Errorf("ParseConfig() = %+v, want nil on error", got)
				}
				return
			case tt.wantErr != nil:
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("ParseConfig() error = %v, want %v", err, tt.wantErr)
				}
				if got != nil {
					t.Errorf("ParseConfig() = %+v, want nil on error", got)
				}
				return
			case err != nil:
				t.Fatalf("ParseConfig() unexpected error: %v", err)
			}

			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ParseConfig() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// errAny is a sentinel used by the table above to mean "any non-ErrNoPromURL error".
var errAny = errors.New("any error")

func TestWriteConfigRoundTrip(t *testing.T) {
	resetState(t)

	want := newConfig(`up{job="rt"}`, "https://prom.example:9090",
		[]string{"a", "b"}, []string{"c", "d"})
	path := filepath.Join(t.TempDir(), "out.yml")

	if err := want.WriteConfig(path); err != nil {
		t.Fatalf("WriteConfig() error = %v", err)
	}

	got := new(Config)
	if err := loadFile(path, got); err != nil {
		t.Fatalf("loadFile() error = %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("round trip = %+v, want %+v", got, want)
	}
}

func TestWriteConfigUsesYAMLKeys(t *testing.T) {
	c := newConfig("q", "http://x", []string{"d"}, []string{"g"})
	path := filepath.Join(t.TempDir(), "out.yml")
	if err := c.WriteConfig(path); err != nil {
		t.Fatalf("WriteConfig() error = %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"promql_query:", "prometheus_url:", "labels:", "delete:", "group_by:"} {
		if !strings.Contains(string(data), key) {
			t.Errorf("output missing key %q:\n%s", key, data)
		}
	}
}

func TestWriteConfigPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix permission bits not meaningful on windows")
	}
	path := filepath.Join(t.TempDir(), "out.yml")
	if err := newConfig("q", "http://x", nil, nil).WriteConfig(path); err != nil {
		t.Fatalf("WriteConfig() error = %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	// The umask may remove bits, but must never leave more than 0640.
	if extra := info.Mode().Perm() &^ 0o640; extra != 0 {
		t.Errorf("file mode %v is more permissive than 0640", info.Mode().Perm())
	}
}

func TestWriteConfigError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "no-such-dir", "out.yml")
	if err := newConfig("q", "http://x", nil, nil).WriteConfig(path); err == nil {
		t.Fatal("WriteConfig() error = nil, want error for nonexistent directory")
	}
}
