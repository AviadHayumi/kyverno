package compiler

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/common/types"
	"github.com/google/cel-go/common/types/ref"
	policiesv1beta1 "github.com/kyverno/api/api/policies.kyverno.io/v1beta1"
	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestIndependentNativeProviders(t *testing.T) {
	// Providers may use the same local function names in different namespaces.
	for _, reverse := range []bool{false, true} {
		c := &compilerImpl{}
		var checks []string
		for i := range 32 {
			name := fmt.Sprintf("provider%d", i)
			var functions []cel.EnvOption
			for _, function := range []string{"first", "second"} {
				functions = append(functions, cel.Function(name+"."+function,
					cel.Overload(name+"_"+function, []*cel.Type{cel.StringType}, cel.BoolType,
						cel.UnaryBinding(func(v ref.Val) ref.Val { return types.Bool(v == types.String(name)) }))))
				checks = append(checks, fmt.Sprintf("%s.%s('%s')", name, function, name))
			}
			c.nativeOptions = append(c.nativeOptions, func(env *cel.Env) (*cel.Env, error) {
				return env.Extend(functions...)
			})
		}
		if reverse {
			slices.Reverse(c.nativeOptions)
		}
		policy := &policiesv1beta1.ValidatingPolicy{Spec: policiesv1beta1.ValidatingPolicySpec{
			Validations: []admissionregistrationv1.Validation{{Expression: strings.Join(checks, " && ")}},
		}}
		compiled, errs := c.Compile(policy, nil)
		if len(errs) != 0 {
			t.Fatal(errs)
		}
		got, _, err := compiled.validations[0].Program.Eval(map[string]any{})
		if err != nil || got != types.True {
			t.Fatalf("reverse=%v: got %v, %v", reverse, got, err)
		}
	}
}

func TestNativeLibraryScope(t *testing.T) {
	opt := cel.Function("demo.accept",
		cel.Overload("demo_accept_string", []*cel.Type{cel.StringType}, cel.BoolType,
			cel.UnaryBinding(func(v ref.Val) ref.Val { return types.Bool(v == types.String("ok")) })))
	// SDK libraries can build a new environment before the next plugin runs.
	first := func(env *cel.Env) (*cel.Env, error) {
		return env.Extend(cel.Constant("first.enabled", cel.BoolType, types.True))
	}
	c := &compilerImpl{nativeOptions: []cel.EnvOption{first, opt}}
	spec := policiesv1beta1.ValidatingPolicySpec{
		Validations: []admissionregistrationv1.Validation{{Expression: "first.enabled && demo.accept(object.name)"}},
	}
	policy := &policiesv1beta1.ValidatingPolicy{Spec: spec}
	compiled, errs := c.Compile(policy, nil)
	if errs != nil {
		t.Fatal(errs)
	}
	for _, name := range []string{"ok", "rejected"} {
		got, _, err := compiled.validations[0].Program.Eval(map[string]any{"object": map[string]any{"name": name}})
		if err != nil || got != types.Bool(name == "ok") {
			t.Errorf("demo.accept(%q) = %v, %v", name, got, err)
		}
	}

	jsonPolicy := policy.DeepCopy()
	jsonPolicy.Spec.EvaluationConfiguration = &policiesv1beta1.EvaluationConfiguration{Mode: "JSON"}
	exception := &policiesv1beta1.PolicyException{}
	exception.Spec.MatchConditions = []admissionregistrationv1.MatchCondition{{Name: "demo", Expression: "demo.accept('ok')"}}
	for _, tc := range []struct {
		name       string
		policy     policiesv1beta1.ValidatingPolicyLike
		exceptions []*policiesv1beta1.PolicyException
	}{
		{"JSON", jsonPolicy, nil},
		{"namespaced", &policiesv1beta1.NamespacedValidatingPolicy{ObjectMeta: metav1.ObjectMeta{Namespace: "team"}, Spec: spec}, nil},
		{"namespaced without namespace", &policiesv1beta1.NamespacedValidatingPolicy{Spec: spec}, nil},
		{"exception", policy, []*policiesv1beta1.PolicyException{exception}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, errs := c.Compile(tc.policy, tc.exceptions)
			if len(errs) == 0 || !strings.Contains(errs.ToAggregate().Error(), "undeclared reference to 'demo'") {
				t.Fatalf("expected an undeclared library error, got %v", errs)
			}
		})
	}
}
