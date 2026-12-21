// SPDX-License-Identifier: Apache-2.0

package main

import (
	"strings"
	"testing"

	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/common/types"
)

func TestRunsOn(t *testing.T) {
	t.Parallel()
	env, err := cel.NewEnv(cel.Lib(KyvernoCEL()), cel.Variable("schedule", cel.StringType))
	if err != nil {
		t.Fatal(err)
	}
	ast, issues := env.Compile("schedules.runsOn(schedule, '2027-01-01')")
	if issues.Err() != nil {
		t.Fatal(issues.Err())
	}
	program, err := env.Program(ast)
	if err != nil {
		t.Fatal(err)
	}
	for spec, want := range map[string]types.Int{
		"0 * * * *":   24,
		"*/5 * * * *": 288,
		"* * * * *":   1440,
		"0 0 1 1 *":   1,
		"59 23 * * *": 1,
		"0 0 2 1 *":   0,
	} {
		got, _, err := program.Eval(map[string]any{"schedule": spec})
		if err != nil || got != want {
			t.Errorf("schedules.runsOn(%q, '2027-01-01') = %v, %v, want %v", spec, got, err, want)
		}
	}
}

func TestInvalidInputs(t *testing.T) {
	t.Parallel()
	for _, spec := range []string{
		"61 * * * *", "@daily", "not-a-schedule", "TZ=Europe/London 0 * * * *",
		strings.Repeat(" ", 256) + "* * * * *",
	} {
		if !types.IsError(runsOn(types.String(spec), types.String("2027-01-01"))) {
			t.Errorf("accepted schedule %q", spec)
		}
	}
	for _, date := range []string{"2027-02-29", "2027-01"} {
		if !types.IsError(runsOn(types.String("0 * * * *"), types.String(date))) {
			t.Errorf("accepted date %q", date)
		}
	}
}
