package cmd

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/spf13/cobra"
)

type cli struct {
	log *slog.Logger

	scanDryRun         bool
	scanSizes          bool
	scanAcceptConsents bool
	resetDryRun        bool
	resetForce         bool
}

func newRootCmd() *cobra.Command {
	var c cli
	var verbose, quiet bool
	var logFormat string
	root := &cobra.Command{
		Use:   "nepenthe",
		Short: "Selective forgetfulness for macOS Time Machine",
		Long:  "Nepenthe manages Time Machine exclusions for build artifacts, caches, and other regenerable directories.",
		Args:  cobra.NoArgs,
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			opts := &slog.HandlerOptions{}
			if verbose {
				opts.Level = slog.LevelDebug
			} else if quiet {
				opts.Level = slog.LevelWarn
			}

			switch logFormat {
			case "json":
				c.log = slog.New(slog.NewJSONHandler(cmd.ErrOrStderr(), opts))
			case "text":
				c.log = slog.New(slog.NewTextHandler(cmd.ErrOrStderr(), opts))
			default:
				return fmt.Errorf("invalid --log-format %q: must be text or json", logFormat)
			}
			return cmd.Context().Err()
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTUI(cmd.Context())
		},
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.PersistentFlags().BoolVarP(&verbose, "verbose", "v", false, "Enable debug logging")
	root.PersistentFlags().BoolVarP(&quiet, "quiet", "q", false, "Only show warnings and errors")
	root.PersistentFlags().StringVar(&logFormat, "log-format", "text", "Log format: text or json")
	root.MarkFlagsMutuallyExclusive("verbose", "quiet")
	root.AddCommand(c.scanCmd(), c.statusCmd(), c.resetCmd(), newVersionCmd())
	return root
}

func Execute(ctx context.Context) error {
	return newRootCmd().ExecuteContext(ctx)
}
