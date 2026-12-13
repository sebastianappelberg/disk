package cmd

import (
	"io"
	"testing"

	"github.com/spf13/cobra"
)

func TestPathCommandsRequireOneArg(t *testing.T) {
	for name, newCmd := range map[string]func() *cobra.Command{
		"clean": NewCmdClean,
		"tree":  NewCmdTree,
	} {
		t.Run(name, func(t *testing.T) {
			cmd := newCmd()
			cmd.SetArgs([]string{})
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			if err := cmd.Execute(); err == nil {
				t.Fatal("expected an error when no path is given")
			}
		})
	}
}
