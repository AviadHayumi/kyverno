// SPDX-License-Identifier: Apache-2.0

// Command smoke evaluates one boolean CEL expression against a JSON object.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/common/types"
	"github.com/kyverno/kyverno/pkg/cel/nativeplugins"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("usage: smoke <object.json> <expression>")
	}
	if err := nativeplugins.LoadFromEnv(); err != nil {
		return err
	}
	root, err := os.OpenRoot(filepath.Dir(args[0]))
	if err != nil {
		return err
	}
	defer root.Close()
	data, err := root.ReadFile(filepath.Base(args[0]))
	if err != nil {
		return err
	}
	var object map[string]any
	if err := json.Unmarshal(data, &object); err != nil {
		return err
	}
	env, err := cel.NewEnv(append(nativeplugins.EnvOptions(), cel.Variable("object", cel.DynType))...)
	if err != nil {
		return err
	}
	ast, issues := env.Compile(args[1])
	if issues.Err() != nil {
		return issues.Err()
	}
	program, err := env.Program(ast)
	if err != nil {
		return err
	}
	result, _, err := program.Eval(map[string]any{"object": object})
	if err != nil {
		return err
	}
	verdict, ok := result.(types.Bool)
	if !ok {
		return fmt.Errorf("expected a boolean result, got %s", result.Type())
	}
	fmt.Println(verdict)
	return nil
}
