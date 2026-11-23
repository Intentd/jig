package plan

// Result is the machine-readable representation of a declaration's plan.
//
// Errors that prevent a plan from being constructed are returned separately
// by buildPlan. Non-fatal issues are included in Warnings.
type Result struct {
	Name        string       `json:"name"`
	Description string       `json:"description,omitempty"`
	Mode        string       `json:"mode"`
	Cluster     string       `json:"cluster,omitempty"`
	Setup       *setupPlan   `json:"setup,omitempty"`
	Steps       []stepPlan   `json:"steps,omitempty"`
	Imports     []importPlan `json:"imports,omitempty"`
	Checks      []checkPlan  `json:"checks,omitempty"`
	Guards      []string     `json:"guards,omitempty"`
	Warnings    warnings     `json:"warnings,omitempty"`
	Summary     summary      `json:"summary"`
}

type setupPlan struct {
	Apply    []applyPlan   `json:"apply,omitempty"`
	Helm     []helmPlan    `json:"helm,omitempty"`
	Wait     []waitPlan    `json:"wait,omitempty"`
	Services []servicePlan `json:"services,omitempty"`
	Data     *dataPlan     `json:"data,omitempty"`
	UI       *uiPlan       `json:"ui,omitempty"`
	// Volumes are the named volumes, by name.
	Volumes map[string]namedVolumePlan `json:"volumes,omitempty"`
	// Networks are the services on each network, when any service names
	// one: services reach each other only on a network they share.
	Networks map[string][]string `json:"networks,omitempty"`
}

// volumePlan is one mount: named, anonymous, bind or tmpfs.
type volumePlan struct {
	Type     string `json:"type"`
	Source   string `json:"source,omitempty"`
	Target   string `json:"target"`
	ReadOnly bool   `json:"readOnly,omitempty"`
}

// namedVolumePlan is a named volume's claim.
type namedVolumePlan struct {
	Size         string `json:"size"`
	StorageClass string `json:"storageClass,omitempty"`
}

// uiPlan is the UI jig up and jig run --keep install. Scope is "cluster"
// (it views the whole cluster, no Secrets), "allowed" (only Views) or
// "restricted" (every namespace but Restricted).
type uiPlan struct {
	Scope      string   `json:"scope"`
	Views      []string `json:"views,omitempty"`
	Restricted []string `json:"restricted,omitempty"`
	Exec       bool     `json:"exec"`
	// Shell are the namespaces it has a shell into when allowed; ShellExcept
	// those it has none into otherwise.
	Shell       []string `json:"shell,omitempty"`
	ShellExcept []string `json:"shellExcept,omitempty"`
}

type servicePlan struct {
	Name       string             `json:"name,omitempty"`
	Image      string             `json:"image"`
	Operations []string           `json:"operations"`
	Build      *serviceBuildPlan  `json:"build,omitempty"`
	Row        *serviceRowPlan    `json:"row,omitempty"`
	Git        *serviceGitPlan    `json:"git,omitempty"`
	Deploy     *serviceDeployPlan `json:"deploy,omitempty"`
}

type serviceBuildPlan struct {
	Context    string `json:"context"`
	Dockerfile string `json:"dockerfile"`
}

type serviceRowPlan struct {
	Entry int    `json:"entry"`
	Index int    `json:"index"`
	Name  string `json:"name"`
	Base  string `json:"base"`
}

type serviceGitPlan struct {
	URL  string `json:"url"`
	At   string `json:"at"`
	Pull string `json:"pull,omitempty"`
}

type imageEnvFromPlan struct {
	Name          string `json:"name"`
	Namespace     string `json:"namespace"`
	WrittenByData bool   `json:"writtenByData"`
}

type serviceDeployPlan struct {
	Name      string          `json:"name"`
	Namespace string          `json:"namespace"`
	Ports     []imagePortPlan `json:"ports,omitempty"`
	Init      []imageInitPlan `json:"init,omitempty"`
	// DependsOn are the images deployed first, each with its condition:
	// started or healthy.
	DependsOn map[string]string `json:"dependsOn,omitempty"`
	// Volumes are the container's mounts.
	Volumes []volumePlan       `json:"volumes,omitempty"`
	Env     []string           `json:"env,omitempty"`
	EnvFrom []imageEnvFromPlan `json:"envFrom,omitempty"`
}

type imagePortPlan struct {
	Port      int32 `json:"port"`
	Exposed   bool  `json:"exposed"`
	Forwarded bool  `json:"forwarded,omitempty"`
	Host      int32 `json:"host,omitempty"`
}

type imageInitPlan struct {
	Name    string   `json:"name"`
	Command []string `json:"command,omitempty"`
	Image   string   `json:"image,omitempty"`
}

type dataPlan struct {
	Namespace string            `json:"namespace"`
	Services  []dataServicePlan `json:"services,omitempty"`
	Operators []string          `json:"operators,omitempty"`
	Secrets   []dataSecretPlan  `json:"secrets,omitempty"`
}

type dataServicePlan struct {
	Name    string `json:"name"`
	Address string `json:"address,omitempty"`
}

type dataSecretPlan struct {
	Name      string   `json:"name"`
	Namespace string   `json:"namespace"`
	Keys      []string `json:"keys,omitempty"`
}

// applyPlan is one manifest applied: a generated one is written at run
// time.
type applyPlan struct {
	Path        string     `json:"path"`
	Description string     `json:"description,omitempty"`
	Generated   bool       `json:"generated,omitempty"`
	Wait        []waitPlan `json:"wait,omitempty"`
}

// helmPlan is one chart installed (helm upgrade --install): its values by
// key only, never a value.
type helmPlan struct {
	Release         string     `json:"release"`
	Chart           string     `json:"chart"`
	Repo            string     `json:"repo,omitempty"`
	Version         string     `json:"version,omitempty"`
	Namespace       string     `json:"namespace"`
	CreateNamespace bool       `json:"createNamespace,omitempty"`
	Description     string     `json:"description,omitempty"`
	ValueFiles      []string   `json:"valueFiles,omitempty"`
	Values          []string   `json:"values,omitempty"`
	Wait            []waitPlan `json:"wait,omitempty"`
}

// waitPlan is one resource waited on: until it exists, or until it is
// ready.
type waitPlan struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Namespace string `json:"namespace,omitempty"`
	Ready     bool   `json:"ready,omitempty"`
	Timeout   string `json:"timeout"`
}

// targetPlan is one object a step acts on.
type targetPlan struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Namespace string `json:"namespace,omitempty"`
}

// commandPlan is one command run, and the exit code it must end with.
type commandPlan struct {
	Run      string `json:"run"`
	ExitCode int    `json:"exitCode"`
}

// stepPlan is one step: what it does, in the order a run does
// it.
type stepPlan struct {
	Index    int           `json:"index"`
	Name     string        `json:"name"`
	Apply    []applyPlan   `json:"apply,omitempty"`
	Helm     *helmPlan     `json:"helm,omitempty"`
	Delete   []string      `json:"delete,omitempty"`
	Commands []commandPlan `json:"commands,omitempty"`
	Wait     []waitPlan    `json:"wait,omitempty"`
	Restart  []targetPlan  `json:"restart,omitempty"`
	// Keep leaves what it did for the imports after it.
	Keep bool `json:"keep,omitempty"`
}

// importPlan is one import, and where a run places it: Runs is "shared"
// (with the other imports, on Cluster or in Context), "fresh" (a cluster
// of its own) or "context".
type importPlan struct {
	Path    string      `json:"path"`
	Name    string      `json:"name"`
	Runs    string      `json:"runs"`
	Cluster string      `json:"cluster,omitempty"`
	Context string      `json:"context,omitempty"`
	Wait    string      `json:"wait,omitempty"`
	Steps   []stepPlan  `json:"steps,omitempty"`
	Checks  []checkPlan `json:"checks,omitempty"`
}

// checkPlan is one check: when it runs, what it checks, and
// what only jig checks of it.
type checkPlan struct {
	Name    string          `json:"name"`
	After   After           `json:"after"`
	Timeout string          `json:"timeout"`
	Wait    string          `json:"wait,omitempty"`
	Checks  []assertionPlan `json:"checks,omitempty"`
	// JigOnly are what only jig checks: stays, settles, a snapshot, the
	// order of timestamps, repeated calls, when/or.
	JigOnly []string `json:"jigOnly,omitempty"`
}

// assertionPlan is one check: its kind (kubectl.get, kubectl.port-forward,
// command, external, …) and what it looks at.
type assertionPlan struct {
	Kind   string `json:"kind"`
	Target string `json:"target"`
}

type warning struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}
type warnings = []warning

type summary struct {
	Steps      int  `json:"steps"`
	Checks     int  `json:"checks"`
	Imports    int  `json:"imports"`
	Aggregator bool `json:"aggregator,omitempty"`
}
