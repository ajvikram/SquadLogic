package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
)

// AppBackend is the interface the CLI needs from the App layer.
type AppBackend interface {
	ListAgents() []map[string]interface{}
	GetAgentStatuses() map[string]string
	StartInvestigation(title, desc, env string, jobDefs []map[string]interface{}) map[string]interface{}
	ListInvestigations() []map[string]interface{}
	GetInvestigation(id string) map[string]interface{}
	Ask(sessionID, query string) interface{}
}

// Runner executes CLI commands.
type Runner struct {
	app AppBackend
}

// NewRunner creates a CLI runner.
func NewRunner(app AppBackend) *Runner {
	return &Runner{app: app}
}

// InvestigationSpec describes a CLI investigation definition (JSON file).
type InvestigationSpec struct {
	Title       string                   `json:"title"`
	Description string                   `json:"description"`
	Environment string                   `json:"environment"`
	Jobs        []map[string]interface{} `json:"jobs"`
}

// Run processes a CLI command.
func (r *Runner) Run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return r.printUsage()
	}

	cmd := args[0]
	rest := args[1:]

	switch cmd {
	case "agents":
		return r.cmdAgents()
	case "status":
		return r.cmdStatus()
	case "ask":
		return r.cmdAsk(rest)
	case "investigate":
		return r.cmdInvestigate(rest)
	case "run":
		return r.cmdRun(rest)
	case "list":
		return r.cmdList()
	case "help":
		return r.printUsage()
	default:
		fmt.Fprintf(os.Stderr, "Unknown command: %s\n", cmd)
		return r.printUsage()
	}
}

func (r *Runner) printUsage() error {
	fmt.Println(`SquadLogic CLI

Usage: squadlogic --cli <command> [args]

Commands:
  agents                List all registered agents and their status
  status                Show agent statuses
  ask <query>           Send a question to the chat orchestrator
  investigate <file>    Run an investigation from a JSON spec file
  run <file>            Alias for investigate
  list                  List all investigations
  help                  Show this help`)
	return nil
}

func (r *Runner) cmdAgents() error {
	agents := r.app.ListAgents()
	fmt.Printf("%-25s %-10s %s\n", "AGENT", "STATUS", "CAPABILITIES")
	fmt.Println(strings.Repeat("-", 80))
	for _, ag := range agents {
		name, _ := ag["name"].(string)
		status, _ := ag["status"].(string)
		caps, _ := ag["capabilities"].([]string)
		capsStr := strings.Join(caps, ", ")
		fmt.Printf("%-25s %-10s %s\n", name, status, capsStr)
	}
	return nil
}

func (r *Runner) cmdStatus() error {
	statuses := r.app.GetAgentStatuses()
	fmt.Printf("%-25s %s\n", "AGENT", "STATUS")
	fmt.Println(strings.Repeat("-", 40))
	for name, status := range statuses {
		fmt.Printf("%-25s %s\n", name, status)
	}
	return nil
}

func (r *Runner) cmdAsk(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: squadlogic --cli ask <query>")
	}
	query := strings.Join(args, " ")
	fmt.Printf("Asking: %s\n\n", query)
	result := r.app.Ask("", query)
	data, _ := json.MarshalIndent(result, "", "  ")
	fmt.Println(string(data))
	return nil
}

func (r *Runner) cmdInvestigate(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: squadlogic --cli investigate <spec.json>")
	}
	specFile := args[0]
	data, err := os.ReadFile(specFile)
	if err != nil {
		return fmt.Errorf("read spec file: %w", err)
	}
	var spec InvestigationSpec
	if err := json.Unmarshal(data, &spec); err != nil {
		return fmt.Errorf("parse spec file: %w", err)
	}

	fmt.Printf("Starting investigation: %s\n", spec.Title)
	fmt.Printf("Description: %s\n", spec.Description)
	fmt.Printf("Environment: %s\n", spec.Environment)
	fmt.Printf("Jobs: %d\n\n", len(spec.Jobs))

	result := r.app.StartInvestigation(spec.Title, spec.Description, spec.Environment, spec.Jobs)
	invID, _ := result["id"].(string)
	fmt.Printf("Investigation started: %s\n", invID)

	// Poll until completion
	fmt.Print("Waiting for completion")
	for i := 0; i < 600; i++ {
		time.Sleep(time.Second)
		inv := r.app.GetInvestigation(invID)
		status, _ := inv["status"].(string)
		if status == "completed" || status == "failed" {
			fmt.Printf("\n\nInvestigation %s: %s\n", invID, status)
			out, _ := json.MarshalIndent(inv, "", "  ")
			fmt.Println(string(out))
			return nil
		}
		fmt.Print(".")
	}
	fmt.Println("\nTimed out waiting for investigation to complete")
	return nil
}

func (r *Runner) cmdRun(args []string) error {
	return r.cmdInvestigate(args)
}

func (r *Runner) cmdList() error {
	invs := r.app.ListInvestigations()
	if len(invs) == 0 {
		fmt.Println("No investigations found.")
		return nil
	}
	fmt.Printf("%-36s %-12s %-20s %s\n", "ID", "STATUS", "STARTED", "TITLE")
	fmt.Println(strings.Repeat("-", 90))
	for _, inv := range invs {
		id, _ := inv["id"].(string)
		status, _ := inv["status"].(string)
		title, _ := inv["title"].(string)
		started, _ := inv["started_at"].(string)
		fmt.Printf("%-36s %-12s %-20s %s\n", id, status, started, title)
	}
	return nil
}
