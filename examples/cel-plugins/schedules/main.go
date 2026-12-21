// SPDX-License-Identifier: Apache-2.0

// Package main provides a CEL function that counts scheduled starts on a UTC date.
package main

import (
	"strings"
	"time"

	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/common/types"
	"github.com/google/cel-go/common/types/ref"
	"github.com/robfig/cron/v3"
)

// KyvernoCEL is the entry point looked up by the plugin loader.
func KyvernoCEL() cel.SingletonLibrary { return library{} }

type library struct{}

func (library) LibraryName() string { return "schedules" }

func (library) CompileOptions() []cel.EnvOption {
	return []cel.EnvOption{
		cel.Function("schedules.runsOn",
			cel.Overload("schedules_runs_on_string_string",
				[]*cel.Type{cel.StringType, cel.StringType}, cel.IntType,
				cel.BinaryBinding(runsOn))),
	}
}

func (library) ProgramOptions() []cel.ProgramOption { return nil }

func runsOn(expression, day ref.Val) ref.Val {
	spec := string(expression.(types.String))
	date := string(day.(types.String))
	if len(date) != len(time.DateOnly) {
		return types.NewErr("schedules.runsOn requires a YYYY-MM-DD date")
	}
	start, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return types.NewErr("schedules.runsOn requires a valid date")
	}
	// Reject time zone directives. The policy checks spec.timeZone separately.
	if len(spec) > 256 || strings.Contains(spec, "=") {
		return types.NewErr("schedules.runsOn requires a UTC schedule of at most 256 bytes")
	}
	parser := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)
	schedule, err := parser.Parse(spec)
	if err != nil {
		return types.NewErr("schedules.runsOn requires a valid five-field schedule")
	}

	// Next excludes the supplied instant. Count midnight but stop before tomorrow.
	cursor := start.Add(-time.Second)
	end := start.Add(24 * time.Hour)
	const minutesPerDay = 24 * 60
	for count := 0; count < minutesPerDay; count++ {
		cursor = schedule.Next(cursor)
		if cursor.IsZero() || !cursor.Before(end) {
			return types.Int(count)
		}
	}
	return types.Int(minutesPerDay)
}

func main() {}
