package cli

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// jig init takes one project name at most; --list and --clear-cache take
// none to check.
func TestInitCmd_Args(t *testing.T) {
	cmd := initCmd()
	cmd.SetArgs([]string{"a", "b"})
	assert.ErrorContains(t, cmd.Execute(), "too many arguments")

	cmd = initCmd()
	cmd.SetArgs([]string{"--list"})
	assert.NoError(t, cmd.Execute())
}

// jig init <name> --pack <pack> extracts the pack into <name>.
func TestInitCmd_Pack(t *testing.T) {
	root := filepath.Join(t.TempDir(), "proj")
	cmd := initCmd()
	cmd.SetArgs([]string{root, "--pack", "commands"})
	require.NoError(t, cmd.Execute())
	assert.FileExists(t, filepath.Join(root, "commands", "jig.yaml"))
}
