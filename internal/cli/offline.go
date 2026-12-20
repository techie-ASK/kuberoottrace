package cli

import (
	"errors"

	"github.com/spf13/cobra"
	"github.com/techie-ASK/kuberoottrace/internal/config"
	"github.com/techie-ASK/kuberoottrace/internal/report"
	"github.com/techie-ASK/kuberoottrace/internal/snapshot"
)

func offlineCommands(code *int) []*cobra.Command {
	var options config.Options
	analyze := &cobra.Command{
		Use: "analyze SNAPSHOT", Short: "Inspect a sanitized snapshot without a cluster", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := options.Validate(false); err != nil {
				return err
			}
			s, err := snapshot.Read(args[0])
			if err != nil {
				return err
			}
			s.Report.Mode = "offline"
			*code = s.Report.ExitCode()
			return report.Write(cmd.OutOrStdout(), options.Output, s.Report)
		},
	}
	analyze.Flags().StringVarP(&options.Output, "output", "o", "text", "Report format (text, json, csv, html or xlsx)")
	var format string
	compare := &cobra.Command{
		Use: "compare BEFORE AFTER", Short: "Compare the evidence and coverage of two compatible snapshots", Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if format != "text" && format != "json" {
				return errors.New("comparison output must be text or json")
			}
			before, err := snapshot.Read(args[0])
			if err != nil {
				return err
			}
			after, err := snapshot.Read(args[1])
			if err != nil {
				return err
			}
			result, err := snapshot.Compare(before, after)
			if err != nil {
				return err
			}
			if result.Changed() {
				*code = 1
			}
			return snapshot.WriteComparison(cmd.OutOrStdout(), format, result)
		},
	}
	compare.Flags().StringVarP(&format, "output", "o", "text", "Comparison format (text or json)")
	return []*cobra.Command{analyze, compare}
}
