package db

import (
	"encoding/json"
	"fmt"
	"runtime"
)

const (
	fofaMCPName           = "FOFA"
	fofaMCPSeededSetting  = "fofa_mcp_seeded_v1"
	fofaMCPEnvPlaceholder = `{"FOFA_EMAIL":"","FOFA_KEY":""}`
)

// fofaMCPSeedSpec is the disabled preset offered on the MCP page. The native
// fofa_search/fofa_account tools are the default path under the required
// sandbox; this row exists for local-mode and externally managed deployments.
// It is a preset, not an automatic credential: no key is stored.
func fofaMCPSeedSpec() (command string, args []string, env string) {
	command = "python3"
	if runtime.GOOS == "windows" {
		// The Windows launcher commonly exposes python.exe rather than python3.
		command = "python"
	}
	return command, []string{"-u", "mcp/fofa_mcp.py"}, fofaMCPEnvPlaceholder
}

// seedFofaMCP inserts the FOFA MCP preset once, disabled, like the AI/ML API
// preset. The marker is written in the same transaction so a failed seed does
// not leave an unmarked row, and a user who deletes the row does not get it back.
func (d *DB) seedFofaMCP() error {
	v, _, err := d.GetSetting(fofaMCPSeededSetting)
	if err != nil {
		return fmt.Errorf("seed fofa mcp: read marker: %w", err)
	}
	if v == "true" {
		return nil
	}
	marker, err := sealSetting(fofaMCPSeededSetting, "true")
	if err != nil {
		return fmt.Errorf("seed fofa mcp: %w", err)
	}
	command, args, env := fofaMCPSeedSpec()
	argsJSON, err := json.Marshal(args)
	if err != nil {
		return fmt.Errorf("seed fofa mcp: encode args: %w", err)
	}
	tx, err := d.Begin()
	if err != nil {
		return fmt.Errorf("seed fofa mcp: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck
	if _, err := tx.Exec(`
INSERT INTO mcp_servers(name, transport, command, args, env, enabled)
	VALUES ($1, 'stdio', $2, $3::jsonb, $4::jsonb, false)
ON CONFLICT (name) DO NOTHING`,
		fofaMCPName, command, string(argsJSON), env); err != nil {
		return fmt.Errorf("seed fofa mcp: %w", err)
	}
	if _, err := tx.Exec(insertSettings+"($1, $2)"+updateSettings, fofaMCPSeededSetting, marker); err != nil {
		return fmt.Errorf("seed fofa mcp: write marker: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("seed fofa mcp: %w", err)
	}
	return nil
}
