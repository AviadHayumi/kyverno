// SPDX-License-Identifier: Apache-2.0

package main

import (
	"testing"

	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/common/types"
)

func TestIsApproved(t *testing.T) {
	t.Parallel()
	env, err := cel.NewEnv(cel.Lib(KyvernoCEL()), cel.Variable("image", cel.StringType))
	if err != nil {
		t.Fatal(err)
	}
	ast, issues := env.Compile("demo.isApproved(image)")
	if issues.Err() != nil {
		t.Fatal(issues.Err())
	}
	program, err := env.Program(ast)
	if err != nil {
		t.Fatal(err)
	}
	for image, want := range map[string]types.Bool{
		"ghcr.io/example/worker:v1":  true,
		"ghcr.io/example2/worker:v1": false,
		"other.example/master:v1":    false,
		"":                           false,
	} {
		got, _, err := program.Eval(map[string]any{"image": image})
		if err != nil || got != want {
			t.Errorf("demo.isApproved(%q) = %v, %v, want %v", image, got, err, want)
		}
	}
}
