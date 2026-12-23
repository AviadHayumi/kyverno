// SPDX-License-Identifier: Apache-2.0

package celplugin

import (
	"embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"text/template"

	"github.com/spf13/cobra"
	apiservercel "k8s.io/apiserver/pkg/cel"
)

// The same name is a CEL namespace, a local directory and a Helm library name.
var pluginName = regexp.MustCompile(`^[a-z][a-z0-9]{0,54}$`)

//go:embed templates/*.tmpl
var files embed.FS

func Command() *cobra.Command {
	return &cobra.Command{
		Use:          "cel-plugin <name>",
		Short:        "Create a Go CEL plugin, unit test and Pod validation policy in a new directory",
		Example:      "  kyverno create cel-plugin acme",
		Args:         cobra.ExactArgs(1),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			if err := scaffold(name); err != nil {
				return err
			}
			cmd.Printf("Created ./%s. Run cd %s && go mod tidy && go test ./...\n", name, name)
			cmd.Println("Only load trusted plugins. The host must use CGO_ENABLED=1 and -tags celplugins.")
			return nil
		},
	}
}

func scaffold(name string) error {
	if id, ok := apiservercel.Escape(name); !ok || id != name || !pluginName.MatchString(name) {
		return fmt.Errorf("expected a non-reserved CEL name matching %s", pluginName)
	}
	tmpl, err := template.ParseFS(files, "templates/*.tmpl")
	if err != nil {
		return err
	}
	if err := os.Mkdir(name, 0o750); err != nil {
		return err
	}
	for _, file := range tmpl.Templates() {
		path := filepath.Join(name, strings.TrimSuffix(file.Name(), ".tmpl"))
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		if err := errors.Join(file.Execute(f, name), f.Close()); err != nil {
			return err
		}
	}
	return nil
}
