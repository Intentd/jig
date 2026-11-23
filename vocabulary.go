package jig

import (
	"github.com/intentd/jig/pkg/check"
	"github.com/intentd/jig/pkg/data"
	"github.com/intentd/jig/pkg/kubectl"
	"github.com/intentd/jig/pkg/plan"
	"github.com/intentd/jig/pkg/spec"
	"gopkg.in/yaml.v3"
)

// A jig's vocabulary, for callers: they import jig, not its packages.
type (
	// The test and its steps.
	Step         = spec.Step
	Steps        = spec.Steps
	ApplyEntry   = spec.ApplyEntry
	ApplyEntries = spec.ApplyEntries
	HelmInstall  = spec.HelmInstall
	HelmInstalls = spec.HelmInstalls
	Wait         = spec.Wait
	Waits        = spec.Waits
	Restart      = spec.Restart
	Restarts     = spec.Restarts
	Command      = spec.Command
	Commands     = spec.Commands
	Paths        = spec.Paths
	Function     = spec.Function
	Functions    = spec.Functions

	Provision       = spec.Provision
	Cluster         = spec.Cluster
	ClusterProvider = spec.ClusterProvider
	Import          = spec.Import

	// Checks and the checks in them.
	After           = spec.After
	Check           = spec.Check
	Checks          = spec.Checks
	CheckScope      = spec.CheckScope
	ResourceCheck   = spec.ResourceCheck
	ExternalCheck   = spec.ExternalCheck
	ExternalChecks  = spec.ExternalChecks
	ChecksInclude   = spec.ChecksInclude
	ExternalInclude = spec.ExternalInclude
	// ServicesInclude, ApplyInclude and HelmInclude are the files
	// services.include, or an include: entry in an apply or helm list,
	// names.
	ServicesInclude       = spec.ServicesInclude
	ApplyInclude          = spec.ApplyInclude
	HelmInclude           = spec.HelmInclude
	Kubectl               = spec.Kubectl
	KubectlGet            = spec.KubectlGet
	KubectlLogs           = spec.KubectlLogs
	LogsPods              = spec.LogsPods
	KubectlDescribe       = spec.KubectlDescribe
	KubectlExec           = spec.KubectlExec
	KubectlApply          = spec.KubectlApply
	KubectlDelete         = spec.KubectlDelete
	KubectlPatch          = spec.KubectlPatch
	KubectlEvents         = spec.KubectlEvents
	KubectlAuth           = spec.KubectlAuth
	KubectlCp             = spec.KubectlCp
	KubectlTop            = spec.KubectlTop
	KubectlLeaderElection = spec.KubectlLeaderElection
	KubectlPortForward    = spec.KubectlPortForward
	KubectlRestart        = spec.KubectlRestart
	KubectlScale          = spec.KubectlScale

	// Side effects.
	OnFailure   = spec.OnFailure
	Finally     = spec.Finally
	SideEffects = spec.SideEffects

	// The data services.
	DataSpec     = data.Spec
	DataService  = data.DataService
	PostgresSpec = data.PostgresSpec
	MariadbSpec  = data.MariadbSpec
	RabbitmqSpec = data.RabbitmqSpec
	RedisSpec    = data.RedisSpec
	KafkaSpec    = data.KafkaSpec
	SecretsSpec  = data.SecretsSpec
	ExportSpec   = data.ExportSpec
	DefineSpec   = data.DefineSpec
)

// PlanFormat is the format for a run's plan: text(default) or json
type PlanFormat = plan.Format

const (
	PlanFormatText PlanFormat = plan.FormatText
	PlanFormatJSON PlanFormat = plan.FormatJSON
)

const (
	AfterStart   = spec.AfterStart
	AfterSteps   = spec.AfterSteps
	ProviderKind = spec.ProviderKind
	ProviderNone = spec.ProviderNone
	LogsPodsAny  = spec.LogsPodsAny
	LogsPodsAll  = spec.LogsPodsAll
)

// ValidLogsPodsValues are kubectl.logs' pods values.
var ValidLogsPodsValues = spec.ValidLogsPodsValues

// ValidClusterProviders returns the supported providers, in display order.
func ValidClusterProviders() []string { return spec.ValidClusterProviders() }

// ApplyShorthand reads an apply written as a path or a list of paths; nil
// when it is neither.
func ApplyShorthand(value *yaml.Node) ApplyEntries { return spec.ApplyShorthand(value) }

// IsChecksIncludeDoc reports whether the file is an expect include.
func IsChecksIncludeDoc(path string) (bool, error) { return spec.IsChecksIncludeDoc(path) }

// IsExternalIncludeDoc reports whether the file is an external check include.
func IsExternalIncludeDoc(path string) (bool, error) { return spec.IsExternalIncludeDoc(path) }

// ValidateKubectl returns every problem with the checks' kubectl
// checks; relative paths resolve against baseDir.
func ValidateKubectl(expects Checks, baseDir string) []error {
	return kubectl.Validate(expects, baseDir)
}

// ValidateKubectlBlock returns every problem with one kubectl block at loc;
// post is set for onFailure and finally.
func ValidateKubectlBlock(loc string, k *Kubectl, baseDir string, post bool) []error {
	return kubectl.ValidateBlock(loc, k, baseDir, post)
}

// ValidateExternal returns every problem with the checks' external
// checks.
func ValidateExternal(expects Checks) []error { return check.ValidateExternal(expects) }

// ValidateExternalCalls returns every problem with the external calls at loc.
func ValidateExternalCalls(loc string, calls []ExternalCheck) []error {
	return check.ValidateExternalCalls(loc, calls)
}
