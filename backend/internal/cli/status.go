package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
)

type serviceStatus struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

func cmdStatus(args []string) error {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	jsonOutput := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	installDir := getInstallDir()
	if _, err := requireInstall(installDir); err != nil {
		return err
	}

	statuses := []serviceStatus{}
	for _, unit := range []string{"whcms-api", "whcms-worker"} {
		// is-active exits non-zero for a stopped unit, its output says why.
		state, _ := output("systemctl", "is-active", unit)
		since, _ := output("systemctl", "show", "-p", "ActiveEnterTimestamp", "--value", unit)
		if state == "active" && since != "" {
			since = "since " + since
		} else {
			since = ""
		}
		statuses = append(statuses, serviceStatus{Name: unit, Status: state, Detail: since})
	}
	containers, err := output("docker", composeArgs(installDir, "ps", "-a", "--format", "{{.Service}}\t{{.State}}\t{{.Status}}")...)
	if err != nil {
		return err
	}
	running := map[string]serviceStatus{}
	for _, line := range strings.Split(containers, "\n") {
		if parts := strings.Split(line, "\t"); len(parts) == 3 {
			running[parts[0]] = serviceStatus{Name: parts[0], Status: parts[1], Detail: parts[2]}
		}
	}
	for _, name := range []string{"postgres", "redis", "rustfs"} {
		s, ok := running[name]
		if !ok {
			s = serviceStatus{Name: name, Status: "missing"}
		}
		statuses = append(statuses, s)
	}

	if *jsonOutput {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(statuses)
	}
	for _, s := range statuses {
		fmt.Printf("%-14s %-10s %s\n", s.Name, s.Status, s.Detail)
	}
	return nil
}

func cmdLogs(args []string) error {
	fs := flag.NewFlagSet("logs", flag.ContinueOnError)
	api := fs.Bool("api", false, "only the API")
	worker := fs.Bool("worker", false, "only the worker")
	follow := fs.Bool("f", false, "keep printing new lines")
	if err := fs.Parse(args); err != nil {
		return err
	}
	journal := []string{"--no-pager", "-n", "100"}
	if *api || !*worker {
		journal = append(journal, "-u", "whcms-api")
	}
	if *worker || !*api {
		journal = append(journal, "-u", "whcms-worker")
	}
	if *follow {
		journal = append(journal, "-f")
	}
	return run("journalctl", journal...)
}
