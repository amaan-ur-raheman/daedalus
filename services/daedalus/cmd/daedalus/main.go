package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/amaan-ur-raheman/daedalus/services/daedalus/agent"
	"github.com/amaan-ur-raheman/daedalus/services/daedalus/config"
	"github.com/amaan-ur-raheman/daedalus/services/daedalus/server"
	"github.com/amaan-ur-raheman/daedalus/services/daedalus/store"
	"github.com/amaan-ur-raheman/daedalus/services/daedalus/tools"
)

var (
	cfgFile string
	verbose bool
)

func main() {
	root := &cobra.Command{
		Use:   "daedalus",
		Short: "Daedalus — Autonomous Cloud Software Engineer",
		Long:  "Daedalus is an autonomous engineering platform composed of intelligent agents.",
	}

	// Flags
	root.PersistentFlags().StringVar(&cfgFile, "config", "", "config file (default: ~/.daedalus/config.yaml)")
	root.PersistentFlags().BoolVarP(&verbose, "verbose", "v", false, "verbose output")

	// Subcommands
	root.AddCommand(serveCmd())
	root.AddCommand(runCmd())
	root.AddCommand(versionCmd())

	if err := root.Execute(); err != nil {
		os.Exit(1)
	}
}

func serveCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "serve",
		Short: "Start the Daedalus server",
		RunE: func(cmd *cobra.Command, args []string) error {
			// Logger
			level := slog.LevelInfo
			if verbose {
				level = slog.LevelDebug
			}
			logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))

			// Config
			cfg, err := config.Load(cfgFile)
			if err != nil {
				return fmt.Errorf("loading config: %w", err)
			}

			// Database
			st, err := store.Open(cfg.Database.Path)
			if err != nil {
				return fmt.Errorf("opening database: %w", err)
			}
			defer st.Close()

			// EventBus
			eventBus := server.NewEventBus(logger)

			// Executor
		publishFn := func(taskID, eventType string, payload interface{}) {
				// Store in DB
				st.AddEvent(taskID, eventType, payload)
				// Broadcast to SSE subscribers
				eventBus.Publish(taskID, eventType, payload)
			}
			noopLLM := &tools.NoopProvider{}
			model := cfg.LLM.Models["planner"]
			executor := agent.NewExecutor(st, noopLLM, model, publishFn, logger)

			// Server
			srv := server.New(cfg, st, executor, eventBus, logger)

			httpServer := &http.Server{
				Addr:         fmt.Sprintf("%s:%d", cfg.Server.Host, cfg.Server.Port),
				Handler:      srv.Handler(),
				ReadTimeout:  30 * time.Second,
				WriteTimeout: 5 * time.Minute, // long for streaming
				IdleTimeout:  120 * time.Second,
			}

			// Graceful shutdown
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer stop()

			go func() {
				<-ctx.Done()
				logger.Info("shutting down...")
				shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				httpServer.Shutdown(shutdownCtx)
			}()

			logger.Info("daedalus server starting", "addr", httpServer.Addr)
			if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				return fmt.Errorf("server error: %w", err)
			}
			return nil
		},
	}
}

func versionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print version",
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Println("daedalus v0.1.0")
		},
	}
}
