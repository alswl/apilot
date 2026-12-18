package main

import (
	"github.com/spf13/cobra"

	"github.com/alswl/apilot/core/pkg/common"
)

func init() {
	var q common.WorkbenchUsageQuery
	cmd := &cobra.Command{
		Use: "usage", Short: "Read recorded Workbench usage and UTC daily trends", Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error { return showWorkbench("workbench.usage", q) },
	}
	flags := cmd.Flags()
	flags.StringVar(&q.View, "view", "", "Usage view (models, sessions, sync)")
	flags.StringVar(&q.From, "from", "", "Inclusive start time (RFC3339)")
	flags.StringVar(&q.To, "to", "", "Exclusive end time (RFC3339)")
	flags.StringVar(&q.GroupBy, "group-by", "", "Sync grouping (connection or scope)")
	flags.StringVar(&q.ConnectorID, "connector", "", "Sync connector ID")
	flags.StringVar(&q.ConnectionID, "connection", "", "Sync parent connection ID")
	flags.StringVar(&q.ScopeID, "scope", "", "Sync scope ID")
	flags.StringVar(&q.Mode, "mode", "", "Sync mode (full or delta)")
	flags.StringVar(&q.Status, "status", "", "Sync run status")
	flags.IntVar(&q.Limit, "limit", 50, "Maximum groups")
	flags.IntVar(&q.Offset, "offset", 0, "Groups to skip")
	for _, flag := range []string{"view", "from", "to"} {
		_ = cmd.MarkFlagRequired(flag)
	}
	workbenchCmd.AddCommand(cmd)
}
