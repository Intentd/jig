package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// The printout says where, what it sees and has a shell into, and the
// token; a scoped UI also says what to set in Headlamp.
func TestPrint(t *testing.T) {
	var b strings.Builder
	Print(&b, 8081, Seen{Shell: []string{"shop"}}, "t0ken", time.Now().Add(TokenTTL))
	out := b.String()
	for _, want := range []string{"http://localhost:8081", "seeing: the whole cluster (no Secrets); shell: shop", "t0ken", "jig ui --token"} {
		assert.Contains(t, out, want)
	}
	assert.NotContains(t, out, "Allowed namespaces")

	b.Reset()
	Print(&b, 8080, Seen{Views: []string{"shop", "data"}}, "t0ken", time.Now())
	assert.Contains(t, b.String(), "Allowed namespaces: shop, data")
}
