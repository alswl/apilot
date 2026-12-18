package main

import "github.com/spf13/cobra"

func init() {
	workbenchCmd.AddCommand(&cobra.Command{
		Use: "assistant-prompt", Short: "Read the effective assistant prompt for this profile", Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error { return showWorkbench("workbench.assistant.prompt", nil) },
	})
}
