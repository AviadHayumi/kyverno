package nativeplugins

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/cel-go/cel"
)

func TestLoadConfig(t *testing.T) {
	for _, raw := range []string{"", "[]"} {
		if opts, err := load(raw); err != nil || len(opts) != 0 {
			t.Fatalf("load(%q) = %v, %v", raw, opts, err)
		}
	}
	for _, raw := range []string{"null", "{}", "[] []", "[", `[{"unknown":1}]`} {
		if _, err := load(raw); err == nil {
			t.Errorf("accepted invalid configuration %q", raw)
		}
	}
	entry := fmt.Sprintf(`{"name":"demo","path":"/plugins/demo.so","sha256":"%s"}`, strings.Repeat("a", 64))
	if !supported {
		if _, err := load("[" + entry + "]"); err == nil || !strings.Contains(err.Error(), "-tags celplugins") {
			t.Fatalf("expected a build instructions error, got %v", err)
		}
		return
	}
	for _, tc := range []struct{ raw, want string }{
		{"[" + entry + "," + entry + "]", "duplicate"},
		{strings.Replace("["+entry+"]", "/plugins/", "", 1), "absolute"},
		{strings.Replace("["+entry+"]", "/plugins/", "/plugins/../", 1), "absolute"},
		{strings.Replace("["+entry+"]", "demo.so", "demo.txt", 1), ".so"},
	} {
		if _, err := load(tc.raw); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("load(%s) expected error containing %q, got %v", tc.raw, tc.want, err)
		}
	}
}

func TestDigest(t *testing.T) {
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	digests := map[string]string{"amd64": a, "arm64": b}
	for _, tc := range []struct {
		cfg  libraryConfig
		want string
	}{
		{libraryConfig{SHA256: a}, a},
		{libraryConfig{SHA256ByArch: digests}, b},
		{libraryConfig{SHA256: a, SHA256ByArch: digests}, ""},
		{libraryConfig{SHA256ByArch: map[string]string{"amd64": a}}, ""},
		{libraryConfig{SHA256: strings.ToUpper(a)}, ""},
		{libraryConfig{SHA256: strings.Repeat("z", 64)}, ""},
		{libraryConfig{SHA256: "abcd"}, ""},
		{libraryConfig{}, ""},
	} {
		got, err := tc.cfg.digest("arm64")
		if got != tc.want || (err != nil) != (tc.want == "") {
			t.Errorf("%+v: got %q, %v, want %q", tc.cfg, got, err, tc.want)
		}
	}
}

func TestVerify(t *testing.T) {
	path := filepath.Join(t.TempDir(), "demo.so")
	data := []byte("fake plugin")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := verify(path, fmt.Sprintf("%x", sha256.Sum256(data))); err != nil {
		t.Fatal(err)
	}
	if err := verify(path, strings.Repeat("0", 64)); err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("expected digest mismatch, got %v", err)
	}
	if err := verify(filepath.Dir(path), ""); err == nil {
		t.Fatal("accepted a directory")
	}
}

type testLibrary string

func (l testLibrary) LibraryName() string               { return string(l) }
func (testLibrary) CompileOptions() []cel.EnvOption     { return nil }
func (testLibrary) ProgramOptions() []cel.ProgramOption { return nil }

func TestLibraryOption(t *testing.T) {
	var nilFactory func() cel.SingletonLibrary
	for _, symbol := range []any{
		nilFactory,
		func() cel.Library { return testLibrary("demo") },
		func() cel.SingletonLibrary { return nil },
		func() cel.SingletonLibrary { return (*testLibrary)(nil) },
		func() cel.SingletonLibrary { return testLibrary("wrong") },
	} {
		if _, err := libraryOption("demo", symbol); err == nil {
			t.Fatal("accepted invalid KyvernoCEL export")
		}
	}
	for _, name := range []string{"demo", "cel.lib.std", "kyverno.cost"} {
		opt, err := libraryOption(name, func() cel.SingletonLibrary { return testLibrary(name) })
		if err != nil {
			t.Fatal(err)
		}
		env, err := cel.NewEnv(opt)
		if name == "demo" {
			if err != nil || !env.HasLibrary(name) {
				t.Fatalf("library not installed: %v", err)
			}
		} else if err == nil {
			t.Errorf("accepted built-in name %q", name)
		}
	}
}
