package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/oae/sensorpanel/pkg/config"
)

const externalPushMaxBytes = 1 << 20

var externalAddress string

var externalCmd = &cobra.Command{
	Use:   "external",
	Short: "Push data to a running dashboard for themes to show",
	Long: `Send values, events and alerts from other programs to the running
dashboard. Themes bind to them through the "external" provider; see
docs/creating-themes.md.

The commands talk to the management API of 'sensorpanel run' on this machine,
so the dashboard must be running with the management server enabled.`,
}

var externalPushCmd = &cobra.Command{
	Use:   "push [file|-]",
	Short: "Push a JSON document of values, events and alerts",
	Long: `Read a JSON document from a file, or from standard input when the file is
omitted or "-", and push it to the running dashboard:

  {"source": "feeder", "ttl_seconds": 180,
   "values": {"office_temp": 24.1, "agents_text": "1 agent waiting"},
   "events": [{"id": "agent-1", "at": "2026-12-15T20:11:00+03:00",
               "text": "Agent finished", "kind": "agent"}],
   "alerts": [{"id": "charge-car", "title": "Charge the car",
               "detail": "26% left", "kind": "car", "priority": 10}]}

Values of a source expire ttl_seconds (default 180) after its last push.
Events are merged by id across sources and kept for 24 hours. The alerts a
source sends replace its previous ones.`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		var input io.Reader = cmd.InOrStdin()
		if len(args) == 1 && args[0] != "-" {
			file, err := os.Open(args[0])
			if err != nil {
				return err
			}
			defer file.Close()
			input = file
		}
		body, err := io.ReadAll(io.LimitReader(input, externalPushMaxBytes+1))
		if err != nil {
			return err
		}
		if len(body) > externalPushMaxBytes {
			return fmt.Errorf("push document is larger than %d bytes", externalPushMaxBytes)
		}
		if !json.Valid(body) {
			return fmt.Errorf("input is not valid JSON")
		}
		response, err := managementRequest(http.MethodPost, "/api/v1/external", body)
		if err != nil {
			return err
		}
		var result struct {
			Source string `json:"source"`
		}
		_ = json.Unmarshal(response, &result)
		fmt.Fprintf(cmd.OutOrStdout(), "Pushed data for source %q\n", result.Source)
		return nil
	},
}

var externalShowCmd = &cobra.Command{
	Use:   "show",
	Short: "Show the merged external data the dashboard holds",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		response, err := managementRequest(http.MethodGet, "/api/v1/external", nil)
		if err != nil {
			return err
		}
		var pretty bytes.Buffer
		if err := json.Indent(&pretty, response, "", "  "); err != nil {
			return err
		}
		fmt.Fprintln(cmd.OutOrStdout(), pretty.String())
		return nil
	},
}

var externalClearCmd = &cobra.Command{
	Use:   "clear <source>",
	Short: "Drop everything a source pushed",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		response, err := managementRequest(http.MethodDelete, "/api/v1/external?source="+url.QueryEscape(args[0]), nil)
		if err != nil {
			return err
		}
		var result struct {
			Cleared bool `json:"cleared"`
		}
		_ = json.Unmarshal(response, &result)
		if result.Cleared {
			fmt.Fprintf(cmd.OutOrStdout(), "Cleared source %q\n", args[0])
		} else {
			fmt.Fprintf(cmd.OutOrStdout(), "Source %q had no data\n", args[0])
		}
		return nil
	},
}

func init() {
	rootCmd.AddCommand(externalCmd)
	externalCmd.AddCommand(externalPushCmd, externalShowCmd, externalClearCmd)
	externalCmd.PersistentFlags().StringVar(&externalAddress, "address", "",
		"Management API address of the running dashboard (default: from the config, 127.0.0.1:19848)")
}

// managementAddress is where the running dashboard's management API listens.
func managementAddress() string {
	if externalAddress != "" {
		return externalAddress
	}
	if cfg, err := config.Load(); err == nil && cfg.Management != nil && cfg.Management.Address != "" {
		return cfg.Management.Address
	}
	return "127.0.0.1:19848"
}

// managementRequest calls the local management API, fetching the session
// token first for anything but a read.
func managementRequest(method, path string, body []byte) ([]byte, error) {
	base := "http://" + managementAddress()
	client := &http.Client{Timeout: 10 * time.Second}
	do := func(method, path string, body []byte, token string) ([]byte, error) {
		request, err := http.NewRequest(method, base+path, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		if body != nil {
			request.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			request.Header.Set("X-SensorPanel-Token", token)
		}
		response, err := client.Do(request)
		if err != nil {
			return nil, fmt.Errorf("cannot reach the dashboard at %s (is 'sensorpanel run' running with the management server on?): %w",
				managementAddress(), err)
		}
		defer response.Body.Close()
		data, err := io.ReadAll(io.LimitReader(response.Body, 8<<20))
		if err != nil {
			return nil, err
		}
		if response.StatusCode < 200 || response.StatusCode > 299 {
			return nil, fmt.Errorf("%s %s: %s: %s", method, path, response.Status, strings.TrimSpace(string(data)))
		}
		return data, nil
	}
	token := ""
	if method != http.MethodGet {
		session, err := do(http.MethodGet, "/api/v1/session", nil, "")
		if err != nil {
			return nil, err
		}
		var parsed struct {
			Token string `json:"token"`
		}
		if err := json.Unmarshal(session, &parsed); err != nil || parsed.Token == "" {
			return nil, fmt.Errorf("the management API gave no session token")
		}
		token = parsed.Token
	}
	return do(method, path, body, token)
}
