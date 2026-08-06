package main

import (
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/spf13/cobra"

	"github.com/amaan-ur-raheman/daedalus/services/daedalus/client"
)

// --- Bubble Tea model ---

type model struct {
	client   *client.Client
	taskID   string
	status   string
	events   []string
	err      error
	done     bool
}

type taskCreatedMsg struct {
	taskID string
	status string
}

type eventMsg struct {
	eventType string
}

type errMsg struct {
	err error
}

func initialModel(serverURL, goal string) model {
	return model{
		client: client.New(serverURL),
	}
}

func (m model) Init() tea.Cmd {
	return nil
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" || msg.String() == "q" {
			return m, tea.Quit
		}
	case taskCreatedMsg:
		m.taskID = msg.taskID
		m.status = msg.status
		return m, nil
	case eventMsg:
		m.events = append(m.events, msg.eventType)
		if msg.eventType == "done" {
			m.done = true
			return m, tea.Quit
		}
		return m, nil
	case errMsg:
		m.err = msg.err
		return m, tea.Quit
	}
	return m, nil
}

func (m model) View() string {
	if m.err != nil {
		return fmt.Sprintf("\n  Error: %v\n\n", m.err)
	}
	if m.taskID == "" {
		return "\n  Submitting task...\n"
	}
	s := fmt.Sprintf("\n  Task: %s [%s]\n", m.taskID, m.status)
	if len(m.events) > 0 {
		s += fmt.Sprintf("  Events: %d received\n", len(m.events))
	}
	if m.done {
		s += "\n  Done!\n"
	}
	return s
}

// --- Run command ---

func runCmd() *cobra.Command {
	var serverURL string

	cmd := &cobra.Command{
		Use:   "run [goal]",
		Short: "Submit a goal to Daedalus and stream results",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			goal := args[0]

			// Check server health
			c := client.New(serverURL)
			if err := c.Health(); err != nil {
				return fmt.Errorf("cannot reach Daedalus server at %s: %w\n\nStart the server with: daedalus serve", serverURL, err)
			}

			// Submit task
			fmt.Printf("  Submitting: %s\n", goal)
			task, err := c.SubmitTask(goal)
			if err != nil {
				return fmt.Errorf("submit failed: %w", err)
			}
			fmt.Printf("  Task created: %s\n", task.ID)

			// Stream events
			fmt.Println("  Streaming events...")
			fmt.Println()
			events := make(chan client.Event, 32)
			go func() {
				if err := c.Stream(task.ID, events); err != nil {
					fmt.Fprintf(os.Stderr, "  Stream error: %v\n", err)
				}
				close(events)
			}()

			// Print events as they arrive
			for evt := range events {
				fmt.Printf("  [%s] %s\n", evt.Type, string(evt.Payload))
				if evt.Type == "done" {
					break
				}
			}

			return nil
		},
	}

	cmd.Flags().StringVar(&serverURL, "server", "http://127.0.0.1:8377", "Daedalus server URL")
	return cmd
}
