// SPDX-License-Identifier: Apache-2.0

package cel

import (
	"fmt"
	"io"
	"slices"
	"strings"

	celgo "github.com/google/cel-go/cel"
	vpolcompiler "github.com/kyverno/kyverno/pkg/cel/policies/vpol/compiler"
	"github.com/spf13/cobra"
)

func Command() *cobra.Command {
	cmd := &cobra.Command{Use: "cel", Short: "Inspect the local CEL environment"}
	var output string
	libraries := &cobra.Command{
		Use:   "libraries",
		Short: "List local CEL libraries and functions for cluster-scoped ValidatingPolicy in Kubernetes mode",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if output != "text" && output != "markdown" {
				return fmt.Errorf("unsupported output %q, expected text or markdown", output)
			}
			env, err := vpolcompiler.NewClusterPolicyEnv()
			if err != nil {
				return err
			}
			_, err = io.WriteString(cmd.OutOrStdout(), inventory(env, output == "markdown"))
			return err
		},
	}
	libraries.Flags().StringVarP(&output, "output", "o", "text", "Output format (text or markdown)")
	cmd.AddCommand(libraries)
	return cmd
}

// CEL exposes library IDs separately from function declarations. A function's
// name does not reliably identify its owning library.
func inventory(env *celgo.Env, markdown bool) string {
	ids := env.Libraries()
	slices.Sort(ids)
	var signatures []string
	for name, fn := range env.Functions() {
		if fn.IsDeclarationDisabled() {
			continue
		}
		for _, overload := range fn.OverloadDecls() {
			args := make([]string, len(overload.ArgTypes()))
			for i, typ := range overload.ArgTypes() {
				args[i] = typ.String()
			}
			call := name
			if overload.IsMemberFunction() && len(args) > 0 {
				call = args[0] + "." + name
				args = args[1:]
			}
			signatures = append(signatures, fmt.Sprintf("%s(%s) -> %s [%s]",
				call, strings.Join(args, ", "), overload.ResultType(), overload.ID()))
		}
	}
	slices.Sort(signatures)

	var title, heading, indent string
	if markdown {
		title, heading, indent = "# ", "## ", "    "
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%sLocal CEL environment for cluster-scoped ValidatingPolicy in Kubernetes mode\n\n", title)
	b.WriteString("Includes operators and internal entries registered in this CLI process.\n")
	fmt.Fprintf(&b, "\n%sLibrary IDs\n\n", heading)
	for _, id := range ids {
		fmt.Fprintln(&b, indent+id)
	}
	fmt.Fprintf(&b, "\n%sFunction signatures [overload ID]\n\n", heading)
	for _, sig := range signatures {
		fmt.Fprintln(&b, indent+sig)
	}
	return b.String()
}
