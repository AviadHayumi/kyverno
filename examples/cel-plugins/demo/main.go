// SPDX-License-Identifier: Apache-2.0

// Package main is an example CEL library built with go build -buildmode=plugin.
package main

import (
	"strings"

	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/common/types"
	"github.com/google/cel-go/common/types/ref"
)

type library struct{}

// KyvernoCEL is the entry point looked up by the plugin loader.
func KyvernoCEL() cel.SingletonLibrary { return library{} }

func (library) LibraryName() string { return "demo" }

func (library) CompileOptions() []cel.EnvOption {
	return []cel.EnvOption{
		cel.Function("demo.isApproved",
			cel.Overload("demo_is_approved_string", []*cel.Type{cel.StringType}, cel.BoolType,
				cel.UnaryBinding(func(image ref.Val) ref.Val {
					return types.Bool(strings.HasPrefix(string(image.(types.String)), "ghcr.io/example/"))
				}))),
	}
}

func (library) ProgramOptions() []cel.ProgramOption { return nil }

func main() {}
