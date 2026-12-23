// Package nativeplugins loads operator-provided CEL libraries once at startup.
// Go plugins execute with the host's privileges. Their files and directories
// must remain read-only to untrusted users for the lifetime of the process.
package nativeplugins

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/google/cel-go/cel"
)

const envVar = "KYVERNO_CEL_LIBRARIES"

type libraryConfig struct {
	Name         string            `json:"name"`
	Path         string            `json:"path"`
	SHA256       string            `json:"sha256"`
	SHA256ByArch map[string]string `json:"sha256ByArch"`
}

var startupOptions atomic.Pointer[[]cel.EnvOption]

var loadOnce = sync.OnceValue(func() error {
	opts, err := load(os.Getenv(envVar))
	if err != nil {
		return fmt.Errorf("%s: %w", envVar, err)
	}
	startupOptions.Store(&opts)
	return nil
})

// LoadFromEnv reads KYVERNO_CEL_LIBRARIES once, before policy compilation starts.
// Failure is terminal. No options are published if any library fails to load.
func LoadFromEnv() error {
	return loadOnce()
}

// EnvOptions returns the startup snapshot. It never loads code or reads files.
func EnvOptions() []cel.EnvOption {
	if opts := startupOptions.Load(); opts != nil {
		return slices.Clone(*opts)
	}
	return nil
}

func load(raw string) ([]cel.EnvOption, error) {
	if raw == "" {
		return nil, nil
	}
	var configs []libraryConfig
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&configs); err != nil {
		return nil, err
	}
	if configs == nil || decoder.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("expected a single JSON array")
	}
	if len(configs) != 0 && !supported {
		return nil, fmt.Errorf("native CEL libraries require a build with -tags celplugins and CGO_ENABLED=1 on Linux, macOS or FreeBSD")
	}

	seen := make(map[string]bool, len(configs))
	for i, cfg := range configs {
		if cfg.Name == "" || strings.TrimSpace(cfg.Name) != cfg.Name {
			return nil, fmt.Errorf("library at index %d has an invalid name", i)
		}
		if seen[cfg.Name] {
			return nil, fmt.Errorf("duplicate library name %q", cfg.Name)
		}
		seen[cfg.Name] = true
		if !filepath.IsAbs(cfg.Path) || filepath.Clean(cfg.Path) != cfg.Path || filepath.Ext(cfg.Path) != ".so" {
			return nil, fmt.Errorf("library %q requires a clean absolute .so path", cfg.Name)
		}
		digest, err := cfg.digest(runtime.GOARCH)
		if err != nil {
			return nil, fmt.Errorf("library %q: %w", cfg.Name, err)
		}
		configs[i].SHA256 = digest
	}

	opts := make([]cel.EnvOption, 0, len(configs))
	for _, cfg := range configs {
		opt, err := cfg.loadOption()
		if err != nil {
			return nil, fmt.Errorf("library %q: %w", cfg.Name, err)
		}
		opts = append(opts, opt)
	}
	return opts, nil
}

func (cfg libraryConfig) loadOption() (cel.EnvOption, error) {
	if err := verify(cfg.Path, cfg.SHA256); err != nil {
		return nil, err
	}
	symbol, err := lookup(cfg.Path)
	if err != nil {
		return nil, err
	}
	return libraryOption(cfg.Name, symbol)
}

func (cfg libraryConfig) digest(arch string) (string, error) {
	if (cfg.SHA256 != "") == (cfg.SHA256ByArch != nil) {
		return "", fmt.Errorf("specify exactly one of sha256 or sha256ByArch")
	}
	digest := cfg.SHA256
	if cfg.SHA256ByArch != nil {
		var ok bool
		digest, ok = cfg.SHA256ByArch[arch]
		if !ok {
			return "", fmt.Errorf("missing sha256ByArch entry for %q", arch)
		}
	}
	if _, err := hex.DecodeString(digest); err != nil || len(digest) != sha256.Size*2 || digest != strings.ToLower(digest) {
		return "", fmt.Errorf("expected a SHA-256 digest of 64 lowercase hexadecimal characters")
	}
	return digest, nil
}

func verify(path, expected string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%q must be a regular file", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, f); err != nil {
		return err
	}
	if hex.EncodeToString(hash.Sum(nil)) != expected {
		return fmt.Errorf("SHA-256 mismatch for %q", path)
	}
	return nil
}

func libraryOption(name string, symbol any) (cel.EnvOption, error) {
	factory, ok := symbol.(func() cel.SingletonLibrary)
	if !ok || factory == nil {
		return nil, fmt.Errorf("expected func KyvernoCEL() cel.SingletonLibrary")
	}
	lib := factory()
	// An interface holding a nil library pointer is itself non-nil.
	if v := reflect.ValueOf(lib); lib == nil || (v.Kind() == reflect.Pointer && v.IsNil()) {
		return nil, fmt.Errorf("KyvernoCEL returned nil")
	}
	if actual := lib.LibraryName(); actual != name {
		return nil, fmt.Errorf("KyvernoCEL returned library %q", actual)
	}
	return func(env *cel.Env) (*cel.Env, error) {
		// cel.Lib silently skips a singleton whose name is already in use.
		// Kyverno's cost library must remain the last library registered.
		if env.HasLibrary(name) || name == "kyverno.cost" {
			return nil, fmt.Errorf("CEL library name %q is already in use", name)
		}
		return cel.Lib(lib)(env)
	}, nil
}
