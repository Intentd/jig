package render

import "sigs.k8s.io/yaml"

// manifest is obj as a file to apply: its YAML without what only the
// server writes, an empty status and a null creationTimestamp, which
// marshalling a typed object leaves in.
func manifest(obj any) ([]byte, error) {
	data, err := yaml.Marshal(obj)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := yaml.Unmarshal(data, &m); err != nil || m == nil {
		return data, err
	}
	delete(m, "status")
	if meta, ok := m["metadata"].(map[string]any); ok && meta["creationTimestamp"] == nil {
		delete(meta, "creationTimestamp")
	}
	return yaml.Marshal(m)
}
