// SPDX-License-Identifier: Apache-2.0

package celplugin

import (
	"bytes"
	"go/format"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/mod/modfile"
)

func TestCommand(t *testing.T) {
	host, err := os.ReadFile("../../../../../../go.mod")
	require.NoError(t, err)
	t.Chdir(t.TempDir())
	cmd := Command()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"acme2"})
	require.NoError(t, cmd.Execute())
	require.Contains(t, out.String(), "go mod tidy")

	read := func(name string) []byte {
		t.Helper()
		data, err := os.ReadFile("acme2/" + name)
		require.NoError(t, err)
		return data
	}
	mod, err := modfile.Parse("go.mod", read("go.mod"), nil)
	require.NoError(t, err)
	require.Equal(t, "example.com/kyverno-cel-acme2", mod.Module.Mod.Path)
	require.Contains(t, string(host), "\ngo "+mod.Go.Version+"\n")
	require.Len(t, mod.Require, 1)
	dep := mod.Require[0].Mod
	require.Equal(t, "github.com/google/cel-go", dep.Path)
	require.Contains(t, string(host), "\n\t"+dep.Path+" "+dep.Version+"\n")

	for _, name := range []string{"main.go", "main_test.go"} {
		source := read(name)
		formatted, err := format.Source(source)
		require.NoError(t, err)
		require.Equal(t, source, formatted)
		require.Contains(t, string(source), "acme2.isApproved")
	}
	require.Contains(t, string(read("policy.yaml")), "object.spec.containers.all(c, acme2.isApproved(c.image))")
	require.ErrorIs(t, scaffold("acme2"), os.ErrExist)
}

func TestInvalidName(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, name := range []string{"", ".", "../escape", "/tmp/plugin", "ac-me", "A", "0abc", "if", "true", strings.Repeat("a", 56)} {
		require.ErrorContains(t, scaffold(name), "expected a non-reserved CEL name", name)
	}
	entries, err := os.ReadDir(".")
	require.NoError(t, err)
	require.Empty(t, entries)
}
