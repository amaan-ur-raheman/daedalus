package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/amaan-ur-raheman/daedalus/services/daedalus/client"
)

// Colors
const (
	colorReset  = "\033[0m"
	colorDim    = "\033[2m"
	colorGreen  = "\033[32m"
	colorYellow = "\033[33m"
	colorBlue   = "\033[34m"
	colorCyan   = "\033[36m"
	colorRed    = "\033[31m"
)

func runCmd() *cobra.Command {
	var serverURL string

	cmd := &cobra.Command{
		Use:   "run [goal]",
		Short: "Submit a goal to Daedalus and stream results",
		Long:  "Submit a natural language goal to the Daedalus agent team.\nThey will plan, implement, test, and deliver working code.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			goal := args[0]

			// Check server health
			c := client.New(serverURL)
			if err := c.Health(); err != nil {
				return fmt.Errorf("cannot reach Daedalus server at %s\n\nStart with: daedalus serve", serverURL)
			}

			// Submit task
			fmt.Printf("\n  %s%s%s\n\n", colorCyan, goal, colorReset)
			fmt.Printf("  %sSubmitting...%s\n", colorDim, colorReset)

			task, err := c.SubmitTask(goal)
			if err != nil {
				return fmt.Errorf("submit failed: %w", err)
			}

			fmt.Printf("  %sTask:%s %s\n\n", colorDim, colorReset, task.ID)

			// Stream events
			events := make(chan client.Event, 32)
			go func() {
				c.Stream(task.ID, events)
				close(events)
			}()

			// Track state
			agents := make(map[string]string) // agent → state
			steps := make(map[string]string)  // step → description

			// Print events as they arrive
			for evt := range events {
				printEvent(evt, agents, steps)
				if evt.Type == "done" || evt.Type == "error" {
					break
				}
			}

			fmt.Println()
			return nil
		},
	}

	cmd.Flags().StringVar(&serverURL, "server", "http://127.0.0.1:8377", "Daedalus server URL")
	return cmd
}

func printEvent(evt client.Event, agents, steps map[string]string) {
	var payload map[string]interface{}
	json.Unmarshal(evt.Payload, &payload)

	switch evt.Type {
	case "connected":
		fmt.Printf("  %s● connected%s\n", colorGreen, colorReset)

	case "status":
		if s, ok := payload["status"].(string); ok {
			switch s {
			case "planning":
				fmt.Printf("  %s▸ planning%s\n", colorYellow, colorReset)
			case "running":
				fmt.Printf("  %s▸ executing plan%s\n", colorYellow, colorReset)
			case "done":
				fmt.Printf("  %s✓ complete%s\n", colorGreen, colorReset)
			case "failed":
				fmt.Printf("  %s✗ failed%s\n", colorRed, colorReset)
			}
		}

	case "plan":
		fmt.Printf("  %s▸ plan created%s\n", colorYellow, colorReset)
		if stepsRaw, ok := payload["steps"].([]interface{}); ok {
			for i, s := range stepsRaw {
				if step, ok := s.(map[string]interface{}); ok {
					id := step["id"].(string)
					agent := step["agent"].(string)
					desc := step["description"].(string)
					steps[id] = desc
					agents[agent] = "idle"
					fmt.Printf("    %s%d.%s %s %s(%s)%s\n", colorDim, i+1, colorReset, desc, colorCyan, agent, colorReset)
				}
			}
		}

	case "step_start":
		agent := payload["agent"].(string)
		desc := payload["description"].(string)
		agents[agent] = "working"
		fmt.Printf("\n  %s▸ %s%s %s\n", colorCyan, agent, colorReset, truncate(desc, 60))

	case "step_done":
		agent := payload["agent"].(string)
		agents[agent] = "done"
		fmt.Printf("  %s  ✓ done%s\n", colorGreen, colorReset)

	case "token":
		if content, ok := payload["content"].(string); ok {
			content = strings.TrimSpace(content)
			if content != "" {
				// Truncate long content
				if len(content) > 200 {
					content = content[:200] + "..."
				}
				fmt.Printf("    %s%s%s\n", colorDim, content, colorReset)
			}
		}

	case "error":
		errMsg := "unknown error"
		if e, ok := payload["error"].(string); ok {
			errMsg = e
		}
		if step, ok := payload["step"].(string); ok {
			errMsg = fmt.Sprintf("[%s] %s", step, errMsg)
		}
		fmt.Printf("  %s✗ error: %s%s\n", colorRed, errMsg, colorReset)

	case "done":
		fmt.Printf("\n  %s✓ done%s\n", colorGreen, colorReset)

	default:
		// Skip unimportant events
	}
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max-3] + "..."
}
