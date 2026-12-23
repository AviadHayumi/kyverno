// SPDX-License-Identifier: Apache-2.0

package cel

import (
	"bytes"
	"strings"
	"testing"

	celgo "github.com/google/cel-go/cel"
	"github.com/stretchr/testify/require"
)

func TestLibraries(t *testing.T) {
	t.Parallel()
	run := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		cmd := Command()
		cmd.SetOut(&out)
		cmd.SetArgs(append([]string{"libraries"}, args...))
		require.NoError(t, cmd.Execute())
		return out.String()
	}

	text := run()
	require.Contains(t, text, "cluster-scoped ValidatingPolicy in Kubernetes mode")
	require.Contains(t, text, "\nkyverno.gzip\n")
	require.Contains(t, text, "gzip.decompress(bytes) -> string [decompress_bytes_string]")
	require.Contains(t, text, "isImage(string) -> bool")
	require.Equal(t, text, run("-o", "text"))
	md := run("-o", "markdown")
	require.Contains(t, md, "## Library IDs\n\n    ")
	require.Contains(t, md, "\n    kyverno.gzip\n")
	require.Contains(t, md, "\n    isImage(string) -> bool")
	require.Equal(t, md, run("--output=markdown"))
}

func TestLibrariesRejectInvalidArguments(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"libraries", "-o", "bad"}, {"libraries", "extra"}} {
		cmd := Command()
		cmd.SetArgs(args)
		cmd.SilenceErrors, cmd.SilenceUsage = true, true
		require.Error(t, cmd.Execute())
	}
}

func TestInventoryOverloads(t *testing.T) {
	t.Parallel()
	env, err := celgo.NewCustomEnv(celgo.Function("allowed",
		celgo.Overload("string_allowed", []*celgo.Type{celgo.StringType}, celgo.BoolType),
		celgo.MemberOverload("bytes_allowed", []*celgo.Type{celgo.BytesType, celgo.IntType}, celgo.BoolType),
	))
	require.NoError(t, err)
	_, sigs, found := strings.Cut(inventory(env, false), "Function signatures [overload ID]\n\n")
	require.True(t, found)
	require.Equal(t, "allowed(string) -> bool [string_allowed]\nbytes.allowed(int) -> bool [bytes_allowed]\n", sigs)
}
