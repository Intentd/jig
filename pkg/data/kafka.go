package data

import "github.com/intentd/jig/pkg/data/operator"

// kafka is a Kafka cluster (Strimzi, KRaft) with its topics, reached at
// kafka-kafka-bootstrap on the plain listener: a test cluster, no auth.
type kafka struct{ KafkaSpec }

func (kafka) name() string                  { return Kafka }
func (s kafka) settings() DataService       { return s.DataService }
func (kafka) fields() []string              { return []string{"bootstrap"} }
func (kafka) operators() operator.Operators { return operator.Operators{operator.Strimzi} }

func (s kafka) plan(r resolved, _ func() string) part {
	topics := map[string]any{}
	ready := Waits{{Kind: "Kafka", Name: Kafka, Namespace: r.Namespace, Condition: "Ready"}}
	for _, t := range sorted(s.Topics) {
		topics[t] = map[string]any{}
		ready = append(ready, Wait{Kind: "KafkaTopic", Name: t, Namespace: r.Namespace, Condition: "Ready"})
	}
	return part{
		Values: map[string]any{Kafka: map[string]any{
			"replicas": r.Replicas,
			"storage":  map[string]any{"size": r.Storage, "deleteClaim": true},
			"topics":   topics,
		}},
		Conn:  map[string]string{"bootstrap": "kafka-kafka-bootstrap." + r.Namespace + ":9092"},
		Ready: ready,
	}
}
