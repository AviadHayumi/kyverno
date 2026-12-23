package compiler

import (
	"context"
	"fmt"
	"reflect"

	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/common/types"
	"github.com/google/cel-go/ext"
	policieskyvernoio "github.com/kyverno/api/api/policies.kyverno.io"
	policiesv1beta1 "github.com/kyverno/api/api/policies.kyverno.io/v1beta1"
	"github.com/kyverno/kyverno/pkg/cel/compiler"
	"github.com/kyverno/kyverno/pkg/cel/libs"
	"github.com/kyverno/kyverno/pkg/cel/libs/gzip"
	"github.com/kyverno/kyverno/pkg/cel/libs/imagedata"
	"github.com/kyverno/kyverno/pkg/cel/libs/imageverify"
	"github.com/kyverno/kyverno/pkg/cel/nativeplugins"
	imageverifycache "github.com/kyverno/kyverno/pkg/image/verification/cache"
	"github.com/kyverno/kyverno/pkg/logging"
	"github.com/kyverno/kyverno/pkg/registryconfig"
	"github.com/kyverno/kyverno/pkg/toggle"
	kubeutils "github.com/kyverno/kyverno/pkg/utils/kube"
	"github.com/kyverno/sdk/extensions/cel/libs/globalcontext"
	"github.com/kyverno/sdk/extensions/cel/libs/hash"
	"github.com/kyverno/sdk/extensions/cel/libs/http"
	"github.com/kyverno/sdk/extensions/cel/libs/image"
	"github.com/kyverno/sdk/extensions/cel/libs/json"
	"github.com/kyverno/sdk/extensions/cel/libs/math"
	"github.com/kyverno/sdk/extensions/cel/libs/random"
	"github.com/kyverno/sdk/extensions/cel/libs/resource"
	"github.com/kyverno/sdk/extensions/cel/libs/time"
	"github.com/kyverno/sdk/extensions/cel/libs/transform"
	"github.com/kyverno/sdk/extensions/cel/libs/user"
	"github.com/kyverno/sdk/extensions/cel/libs/x509"
	"github.com/kyverno/sdk/extensions/cel/libs/yaml"
	"k8s.io/apimachinery/pkg/util/validation/field"
	"k8s.io/apimachinery/pkg/util/version"
	apiservercel "k8s.io/apiserver/pkg/cel"
	"k8s.io/apiserver/pkg/cel/environment"
	corev1listers "k8s.io/client-go/listers/core/v1"
)

var (
	vpolCompilerVersion = version.MajorMinor(1, 0)
	compileError        = "validating policy compiler " + vpolCompilerVersion.String() + " error: %s"
)

type Exception struct {
	AllowedImages []string `cel:"allowedImages"`
	AllowedValues []string `cel:"allowedValues"`
}

type Compiler interface {
	Compile(policy policiesv1beta1.ValidatingPolicyLike, exceptions []*policiesv1beta1.PolicyException) (*Policy, field.ErrorList)
}

// LoadNativePlugins checks the configured libraries against the full policy
// environment before the controller starts serving requests or the CLI runs.
func LoadNativePlugins() error {
	if err := nativeplugins.LoadFromEnv(); err != nil {
		return err
	}
	if len(nativeplugins.EnvOptions()) == 0 {
		return nil
	}
	env, err := NewClusterPolicyEnv()
	if err != nil {
		return err
	}
	// Program construction checks bindings that environment creation cannot.
	ast, issues := env.Compile("true")
	if issues.Err() != nil {
		return issues.Err()
	}
	_, err = compiler.NewProgram(env, ast)
	return err
}

// NewClusterPolicyEnv builds the Kubernetes-mode, cluster-scoped ValidatingPolicy
// environment for offline inspection and startup checks. Its clients are fakes.
func NewClusterPolicyEnv() (*cel.Env, error) {
	env, _, err := createBaseVpolEnv(libs.NewFakeContextProvider(), "", true, nativeplugins.EnvOptions()...)
	return env, err
}

// NewCompiler builds a vpol compiler with tracing off, as admission, background and reports use
// it. For `kyverno apply --explain`, see NewCompilerWithTrace.
func NewCompiler(opts ...Option) Compiler {
	return NewCompilerWithTrace(false, opts...)
}

// Option configures a vpol compiler.
type Option func(*compilerImpl)

// WithImageVerification sets what the image verification CEL functions
// (verifyImageSignatures, verifyAttestationSignatures, getImageData,
// extractPayload) use at evaluation time. secrets provides pull secrets and
// verification keys; a namespaced policy only reads secrets in its own namespace.
// cache stores verification verdicts across requests. Both are optional: without
// this option, registry access uses only the global registry options and every
// evaluation verifies again.
func WithImageVerification(secrets corev1listers.SecretLister, cache imageverifycache.Client) Option {
	return func(c *compilerImpl) {
		c.imageVerification = imageVerificationConfig{secrets: secrets, cache: cache}
	}
}

type imageVerificationConfig struct {
	secrets corev1listers.SecretLister
	cache   imageverifycache.Client
}

// NewCompilerWithTrace is NewCompiler with decision tracing optionally turned on, for
// `kyverno apply --explain`: when trace is true, match conditions, variables and validations keep
// their ASTs so each evaluation can record what every expression resolved to. It is a separate
// constructor so that NewCompiler, which admission, background and reports use, can never turn
// tracing on by accident.
func NewCompilerWithTrace(trace bool, opts ...Option) Compiler {
	c := &compilerImpl{trace: trace, nativeOptions: nativeplugins.EnvOptions()}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

type compilerImpl struct {
	trace             bool
	imageVerification imageVerificationConfig
	nativeOptions     []cel.EnvOption
}

// newImageVerification builds the policy's image verification functions. They are
// bound to a request-scoped runtime on every evaluation, see Policy.bindImageVerification.
func (c *compilerImpl) newImageVerification(policy policiesv1beta1.ValidatingPolicyLike, env *cel.Env, kubernetes bool) *imageVerification {
	namespace := policy.GetNamespace()
	logger := logging.WithName("vpol/imageverify").WithValues("policy", policy.GetName(), "namespace", namespace)
	return &imageVerification{
		funcs:   imageverify.NewStandaloneFuncs(logger, namespace, c.imageVerification.secrets, env.CELTypeAdapter()),
		secrets: kubeutils.ScopeSecretLister(c.imageVerification.secrets, namespace),
		cache:   c.imageVerification.cache,

		kubernetes: kubernetes,
	}
}

func (c *compilerImpl) Compile(policy policiesv1beta1.ValidatingPolicyLike, exceptions []*policiesv1beta1.PolicyException) (*Policy, field.ErrorList) {
	switch policy.GetValidatingPolicySpec().EvaluationMode() {
	case policieskyvernoio.EvaluationModeJSON:
		return c.compileForJSON(policy, exceptions)
	case policieskyvernoio.EvaluationModeKubernetes:
		return c.compileForKubernetes(policy, exceptions)
	default:
		// other modes, such as Envoy or HTTP, belong to other controllers and must never reach this compiler
		path := field.NewPath("spec", "evaluation", "mode")
		return nil, field.ErrorList{field.NotSupported(path, policy.GetValidatingPolicySpec().EvaluationMode(), []string{policieskyvernoio.EvaluationModeKubernetes, policieskyvernoio.EvaluationModeJSON})}
	}
}

func (c *compilerImpl) compileForKubernetes(policy policiesv1beta1.ValidatingPolicyLike, exceptions []*policiesv1beta1.PolicyException) (*Policy, field.ErrorList) {
	var allErrs field.ErrorList
	var opts []cel.EnvOption
	if policy.GetKind() == policieskyvernoio.ValidatingPolicyKind && policy.GetNamespace() == "" {
		opts = c.nativeOptions
	}
	env, variablesProvider, err := createBaseVpolEnv(libs.GetLibsCtx(), policy.GetNamespace(), true, opts...)
	if err != nil {
		return nil, append(allErrs, field.InternalError(nil, fmt.Errorf(compileError, err)))
	}

	path := field.NewPath("spec")
	spec := policy.GetValidatingPolicySpec()
	// append a place holder error to the errors list to be displayed in case the error list was returned
	allErrs = append(allErrs, field.InternalError(nil, fmt.Errorf(compileError, "failed to compile policy")))

	matchConditions := make([]cel.Program, 0, len(spec.MatchConditions))
	var tracedMatchConditions []compiler.TracedProgram
	{
		path := path.Child("matchConditions")
		programs, traced, errs := compiler.CompileMatchConditionsWithTrace(path, env, c.trace, spec.MatchConditions...)
		if errs != nil {
			return nil, append(allErrs, errs...)
		}
		matchConditions = append(matchConditions, programs...)
		tracedMatchConditions = traced
	}

	variables, tracedVariables, errs := compiler.CompileVariablesWithTrace(path.Child("variables"), env, variablesProvider, c.trace, spec.Variables...)
	if errs != nil {
		return nil, append(allErrs, errs...)
	}

	validations := make([]compiler.Validation, 0, len(spec.Validations))
	{
		path := path.Child("validations")
		for i, rule := range spec.Validations {
			path := path.Index(i)
			program, errs := compiler.CompileValidation(path, env, rule, c.trace)
			if errs != nil {
				return nil, append(allErrs, errs...)
			}
			validations = append(validations, program)
		}
	}
	auditAnnotations, errs := compiler.CompileAuditAnnotations(path.Child("auditAnnotations"), env, spec.AuditAnnotations...)
	if errs != nil {
		return nil, append(allErrs, errs...)
	}
	compiledExceptions, errs := compileExceptions(policy.GetNamespace(), exceptions)
	if errs != nil {
		return nil, append(allErrs, errs...)
	}
	return &Policy{
		mode:                  policieskyvernoio.EvaluationModeKubernetes,
		failurePolicy:         policy.GetFailurePolicy(toggle.FromContext(context.TODO()).ForceFailurePolicyIgnore()),
		matchConstraints:      spec.MatchConstraints,
		matchConditions:       matchConditions,
		variables:             variables,
		validations:           validations,
		auditAnnotations:      auditAnnotations,
		exceptions:            compiledExceptions,
		trace:                 c.trace,
		imageVerification:     c.newImageVerification(policy, env, true),
		tracedMatchConditions: tracedMatchConditions,
		tracedVariables:       tracedVariables,
	}, nil
}

func (c *compilerImpl) compileForJSON(policy policiesv1beta1.ValidatingPolicyLike, exceptions []*policiesv1beta1.PolicyException) (*Policy, field.ErrorList) {
	var allErrs field.ErrorList
	env, variablesProvider, err := createBaseVpolEnv(libs.GetLibsCtx(), policy.GetNamespace(), true)
	if err != nil {
		return nil, append(allErrs, field.InternalError(nil, fmt.Errorf(compileError, err)))
	}

	path := field.NewPath("spec")
	spec := policy.GetValidatingPolicySpec()

	matchConditions := make([]cel.Program, 0, len(spec.MatchConditions))
	var tracedMatchConditions []compiler.TracedProgram
	{
		path := path.Child("matchConditions")
		programs, traced, errs := compiler.CompileMatchConditionsWithTrace(path, env, c.trace, spec.MatchConditions...)
		if errs != nil {
			return nil, append(allErrs, errs...)
		}
		matchConditions = append(matchConditions, programs...)
		tracedMatchConditions = traced
	}

	env, err = env.Extend(
		cel.Variable(compiler.VariablesKey, compiler.VariablesType),
	)
	if err != nil {
		return nil, append(allErrs, field.InternalError(nil, err))
	}

	variables, tracedVariables, errs := compiler.CompileVariablesWithTrace(path.Child("variables"), env, variablesProvider, c.trace, spec.Variables...)
	if errs != nil {
		return nil, append(allErrs, errs...)
	}

	validations := make([]compiler.Validation, 0, len(spec.Validations))
	{
		path := path.Child("validations")
		for i, rule := range spec.Validations {
			path := path.Index(i)
			program, errs := compiler.CompileValidation(path, env, rule, c.trace)
			if errs != nil {
				return nil, append(allErrs, errs...)
			}
			validations = append(validations, program)
		}
	}

	compiledExceptions, errs := compileExceptions(policy.GetNamespace(), exceptions)
	if errs != nil {
		return nil, append(allErrs, errs...)
	}

	return &Policy{
		mode:                  policieskyvernoio.EvaluationModeJSON,
		failurePolicy:         policy.GetFailurePolicy(toggle.FromContext(context.TODO()).ForceFailurePolicyIgnore()),
		matchConditions:       matchConditions,
		variables:             variables,
		validations:           validations,
		exceptions:            compiledExceptions,
		trace:                 c.trace,
		imageVerification:     c.newImageVerification(policy, env, false),
		tracedMatchConditions: tracedMatchConditions,
		tracedVariables:       tracedVariables,
	}, nil
}

// createBaseVpolEnv builds the environment ValidatingPolicy expressions compile against.
// withPolicyScope declares `variables` and `exceptions`, which hold nothing until the policy runs
// and are unknowable to the exception webhook, so exception expressions compile without them.
func createBaseVpolEnv(libsctx libs.Context, namespace string, withPolicyScope bool, nativeOptions ...cel.EnvOption) (*cel.Env, *compiler.VariablesProvider, error) {
	baseOpts := compiler.DefaultEnvOptionsWithCompat()
	baseOpts = append(baseOpts,
		cel.Variable(compiler.NamespaceObjectKey, compiler.NamespaceType.CelType()),
		cel.Variable(compiler.ObjectKey, cel.DynType),
		cel.Variable(compiler.OldObjectKey, cel.DynType),
		cel.Variable(compiler.RequestKey, compiler.RequestType.CelType()),
		cel.Types(compiler.NamespaceType.CelType()),
		cel.Types(compiler.RequestType.CelType()),
	)
	if withPolicyScope {
		baseOpts = append(baseOpts, cel.Variable(compiler.VariablesKey, compiler.VariablesType))
	}

	env := environment.MustBaseEnvSet(vpolCompilerVersion).StoredExpressionsEnv()
	variablesProvider := compiler.NewVariablesProvider(env.CELTypeProvider())
	declProvider := apiservercel.NewDeclTypeProvider(compiler.NamespaceType, compiler.RequestType)
	declOptions, err := declProvider.EnvOptions(variablesProvider)
	if err != nil {
		return nil, nil, err
	}

	baseOpts = append(baseOpts, declOptions...)

	// the custom types have to be registered after the decl options have been registered, because these are what allow
	// go struct type resolution
	libEnvOpts := []cel.EnvOption{
		ext.NativeTypes(reflect.TypeFor[libs.Exception](), imageverify.RuntimeType, ext.ParseStructTags(true)),
	}
	// must be declared here, while ext.NativeTypes' provider is the active one; appending them after
	// the libraries below leaves the libs.Exception and imageverify.Runtime types unresolvable.
	// Exception expressions can't verify images: the runtime is only bound while a policy evaluates.
	if withPolicyScope {
		libEnvOpts = append(libEnvOpts,
			cel.Variable(compiler.ExceptionsKey, types.NewObjectType("libs.Exception")),
			imageverify.RuntimeVariable(),
			imageverify.Functions(),
		)
	}
	libEnvOpts = append(libEnvOpts,
		globalcontext.Lib(
			globalcontext.Context{ContextInterface: compiler.ConfineGlobalContext(libsctx, namespace)},
			globalcontext.Latest(),
		),
		resource.Lib(
			resource.Context{ContextInterface: libsctx},
			namespace,
			resource.Latest(),
		),
		image.Lib(
			image.Latest(),
		),
		imagedata.Lib(
			imagedata.Context{ContextInterface: libsctx},
			imagedata.Latest(),
			// this policy doesn't have a way to specify registry credentials, only the ivpol does.
			nil, // global credentials: the context provider fetches and caches with them
			registryconfig.Global().NameOptions(),
			registryconfig.Global().Transport(),
		),
		user.Lib(
			user.Latest(),
		),
		hash.Lib(
			hash.Latest(),
		),
		math.Lib(
			math.Latest(),
		),
		json.Lib(
			&json.JsonImpl{},
			json.Latest(),
		),
		yaml.Lib(
			&yaml.YamlImpl{},
			yaml.Latest(),
		),
		random.Lib(
			random.Latest(),
		),
		x509.Lib(
			x509.Latest(),
		),
		time.Lib(
			time.Latest(),
		),
		transform.Lib(
			transform.Latest(),
		),
		gzip.Lib(
			gzip.Latest(), 0,
		),
		http.Lib(
			http.Context{ContextInterface: libs.NewMockAwareHTTPContext(compiler.NewLazyCELHTTPContext(namespace), libsctx.GetHTTPMocks())},
			http.Latest(),
		),
	)

	// The HTTP library and plugins can call Extend, which eagerly builds the
	// type checker. Extend again so it sees each plugin's declarations.
	for _, option := range nativeOptions {
		libEnvOpts = append(libEnvOpts, func(env *cel.Env) (*cel.Env, error) {
			return env.Extend(option)
		})
	}

	// compiler.BaseEnvSet, not base.Extend: registers CostLib last, in this one Extend
	// call (see pkg/cel/compiler/env.go).
	extendedBase, err := compiler.BaseEnvSet(vpolCompilerVersion,
		environment.VersionedOptions{
			IntroducedVersion: vpolCompilerVersion,
			EnvOptions:        baseOpts,
		},
		// libraries
		environment.VersionedOptions{
			IntroducedVersion: vpolCompilerVersion,
			EnvOptions:        libEnvOpts,
		},
	)
	if err != nil {
		return nil, nil, err
	}

	return extendedBase.StoredExpressionsEnv(), variablesProvider, nil
}

// NewExceptionEnv builds the environment a PolicyException's expressions compile against.
// Exported so the webhook can reject a malformed one up front: an exception that fails to compile
// takes down every policy it references, and writing one needs access to a single namespace.
func NewExceptionEnv(namespace string) (*cel.Env, error) {
	env, _, err := createBaseVpolEnv(libs.GetLibsCtx(), namespace, false)
	return env, err
}

func compileExceptions(namespace string, exceptions []*policiesv1beta1.PolicyException) ([]compiler.Exception, field.ErrorList) {
	if len(exceptions) == 0 {
		return nil, nil
	}
	env, err := NewExceptionEnv(namespace)
	if err != nil {
		return nil, field.ErrorList{field.InternalError(nil, fmt.Errorf(compileError, err))}
	}
	return compiler.CompileExceptionsWithValidations(env, exceptions)
}
