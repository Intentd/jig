package data

import (
	"fmt"
	"reflect"
)

// Session holds the data services plan shared by declarations in a suite.
type Session struct {
	declared *Spec
	plan     *Plan
}

// NewSession creates a suite data services session, optionally seeded with
// the data services plan already created by the parent declaration.
func NewSession(declared *Spec, p *Plan) *Session {
	return &Session{
		declared: declared,
		plan:     p,
	}
}

// Plan returns the plan for declared.
//
// On a shared cluster, declarations must use the same data services. The first
// declaration creates the plan; subsequent matching declarations reuse it,
// including its generated passwords.
func (s *Session) Plan(declared *Spec, shared bool) (*Plan, error) {
	if s == nil || !shared || declared == nil {
		return New(declared, Password)
	}

	switch {
	case s.plan == nil:
		p, err := New(declared, Password)
		if err != nil {
			return nil, err
		}

		s.declared = declared
		s.plan = p
		return p, nil

	case reflect.DeepEqual(s.declared, declared):
		return s.plan, nil

	default:
		return nil, fmt.Errorf(
			"this import declares another data than the suite's, on the same cluster: one instance per service, with fixed names; give it freshCluster: true",
		)
	}
}

// DataService is the configuration every data service shares: where the
// instance lives, how it authenticates, and how big it is.
//
// It is embedded by each dependency type.
type DataService struct {
	// Namespace for this instance. Default: the data services' namespace.
	Namespace string `yaml:"namespace,omitempty"`
	// User is the application user (a login role for Postgres). Default: "app".
	User string `yaml:"user,omitempty"`
	// Database is the user's database. Default: "app".
	Database string `yaml:"database,omitempty"`
	// Password is the user's (or Redis's) password. Default: generated per
	// run.
	Password string `yaml:"password,omitempty"`
	// Storage is the volume size. Default: "1Gi".
	Storage string `yaml:"storage,omitempty"`
	// Replicas is the replica count. Default: 1.
	Replicas int `yaml:"replicas,omitempty"`
}

// Spec declares the data services a run needs and the Secrets that carry
// their connection details to the workload.
//
// jig installs the operators the declared services need, then the
// data-services chart with values built from the declaration, waits for each
// instance, and writes the Secrets. Names and addresses are fixed (one
// instance per service, named for it), so nothing is read back.
type Spec struct {
	// Namespace is where the instances live. Default: "data".
	Namespace string `yaml:"namespace,omitempty"`

	// Postgres, MariaDB (MySQL protocol), RabbitMQ, Redis and Kafka declare
	// the services. Each is optional; only what is declared is installed.
	Postgres *PostgresSpec `yaml:"postgres,omitempty"`
	Mariadb  *MariadbSpec  `yaml:"mariadb,omitempty"`
	Rabbitmq *RabbitmqSpec `yaml:"rabbitmq,omitempty"`
	Redis    *RedisSpec    `yaml:"redis,omitempty"`
	Kafka    *KafkaSpec    `yaml:"kafka,omitempty"`

	// Secrets declares how the resolved connection details reach the
	// workload: export writes the tool's canonical variables, define writes
	// Secrets the test names with the app's own keys.
	Secrets *SecretsSpec `yaml:"secrets,omitempty"`
}

// PostgresSpec declares a Postgres instance.
type PostgresSpec struct {
	DataService `yaml:",inline"`
}

// MariadbSpec declares a MariaDB instance; it speaks the MySQL protocol.
type MariadbSpec struct {
	DataService `yaml:",inline"`
}

// RabbitmqSpec declares a RabbitMQ instance.
type RabbitmqSpec struct {
	DataService `yaml:",inline"`
	// Vhosts lists the vhosts to create, the user with full permissions on
	// each. Default: [app].
	Vhosts []string `yaml:"vhosts,omitempty"`
}

// RedisSpec declares a Redis instance.
type RedisSpec struct {
	DataService `yaml:",inline"`
}

// KafkaSpec declares a Kafka instance.
type KafkaSpec struct {
	DataService `yaml:",inline"`
	// Topics lists the topics to create.
	Topics []string `yaml:"topics,omitempty"`
}

// SecretsSpec declares how dependency connection details reach the
// workload. export and define are independent and composable in one spec.
type SecretsSpec struct {
	// Export writes the tool's canonical variables (POSTGRES_URL, REDIS_HOST,
	// …) for the named tools into one Secret.
	Export *ExportSpec `yaml:"export,omitempty"`

	// Define writes Secrets the test names, with the app's own keys and
	// resolver paths.
	Define map[string]DefineSpec `yaml:"define,omitempty"`
}

// ExportSpec writes the canonical variables for the named tools.
type ExportSpec struct {
	// Tools names the dependencies to export. Omitted: all declared.
	Tools []string `yaml:"tools,omitempty"`
	// Name is the Secret name. Default: "data services".
	Name string `yaml:"name,omitempty"`
	// Namespace is the Secret namespace. Default: "default".
	Namespace string `yaml:"namespace,omitempty"`
}

// DefineSpec is a Secret the test names.
type DefineSpec struct {
	// Namespace is the Secret namespace. Default: "default".
	Namespace string `yaml:"namespace,omitempty"`
	// Keys maps the app's variable names to connection details, each
	// tool.field:
	//
	//	keys:
	//	  DATABASE_URL: postgres.url
	//	  KAFKA_BOOTSTRAP: kafka.bootstrap
	Keys map[string]string `yaml:"keys"`
}
