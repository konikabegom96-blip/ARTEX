package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func readFofaMCP(t *testing.T, d *DB) (command string, args []string, env map[string]string, enabled, found bool) {
	t.Helper()
	var argsRaw, envRaw []byte
	err := d.QueryRow(`SELECT COALESCE(command,''), args, env, enabled FROM mcp_servers WHERE name=$1`, fofaMCPName).
		Scan(&command, &argsRaw, &envRaw, &enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, nil, false, false
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(argsRaw, &args); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(envRaw, &env); err != nil {
		t.Fatal(err)
	}
	return command, args, env, enabled, true
}

func TestFofaMCPSeedSpec(t *testing.T) {
	command, args, env := fofaMCPSeedSpec()
	if command == "" || len(args) != 2 || args[1] != "mcp/fofa_mcp.py" {
		t.Fatalf("unexpected FOFA MCP seed: command=%q args=%v", command, args)
	}
	var parsed map[string]string
	if err := json.Unmarshal([]byte(env), &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed["FOFA_EMAIL"] != "" || parsed["FOFA_KEY"] != "" || len(parsed) != 2 {
		t.Fatalf("unexpected preset env: %v", parsed)
	}
}

func TestMergedWinPackSkillsHaveDefaultVisibility(t *testing.T) {
	for _, name := range []string{"fofa-recon", "passive-recon", "web-fingerprint", "poc-kb"} {
		agents := builtinSkillVisibility[name]
		if len(agents) == 0 {
			t.Errorf("merged skill %s has no default agent visibility", name)
		}
		for _, want := range []string{"pentest", "worker"} {
			found := false
			for _, key := range agents {
				if key == want {
					found = true
				}
			}
			if !found {
				t.Errorf("merged skill %s is not visible to %s: %v", name, want, agents)
			}
		}
	}
}

func TestSeedFofaMCP(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	origSetting, origHad, _ := d.GetSetting(fofaMCPSeededSetting)
	var origRow sql.NullString
	if err := d.QueryRow(`SELECT row_to_json(m)::text FROM mcp_servers m WHERE name=$1`, fofaMCPName).Scan(&origRow); err != nil && !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupExec(t, d, `DELETE FROM mcp_servers WHERE name=$1`, fofaMCPName)
		if origRow.Valid {
			cleanupExec(t, d, `INSERT INTO mcp_servers SELECT * FROM json_populate_record(NULL::mcp_servers, $1::json)`, origRow.String)
		}
		if origHad {
			cleanupErr(t, "restore fofa marker", d.SetSetting(fofaMCPSeededSetting, origSetting))
		} else {
			cleanupExec(t, d, `DELETE FROM settings WHERE key=$1`, fofaMCPSeededSetting)
		}
		d.Close()
	})
	reset := func() {
		cleanupExec(t, d, `DELETE FROM mcp_servers WHERE name=$1`, fofaMCPName)
		cleanupExec(t, d, `DELETE FROM settings WHERE key=$1`, fofaMCPSeededSetting)
	}

	reset()
	if err := d.seedBuiltins(); err != nil {
		t.Fatal(err)
	}
	command, args, env, enabled, found := readFofaMCP(t, d)
	if !found {
		t.Fatal("FOFA MCP preset not seeded")
	}
	if enabled {
		t.Fatal("FOFA MCP preset must be disabled by default")
	}
	wantCommand, wantArgs, _ := fofaMCPSeedSpec()
	if command != wantCommand || len(args) != len(wantArgs) || args[1] != wantArgs[1] {
		t.Fatalf("preset = %q %v, want %q %v", command, args, wantCommand, wantArgs)
	}
	if env["FOFA_EMAIL"] != "" || env["FOFA_KEY"] != "" {
		t.Fatalf("preset must not contain credentials: %v", env)
	}

	if _, err := d.Exec(`UPDATE mcp_servers SET enabled=true, env='{"FOFA_EMAIL":"a@example.test","FOFA_KEY":"user-key"}' WHERE name=$1`, fofaMCPName); err != nil {
		t.Fatal(err)
	}
	if err := d.seedBuiltins(); err != nil {
		t.Fatal(err)
	}
	_, _, env, enabled, _ = readFofaMCP(t, d)
	if !enabled || env["FOFA_KEY"] != "user-key" {
		t.Fatalf("restart clobbered the user's FOFA row: enabled=%v env=%v", enabled, env)
	}

	cleanupExec(t, d, `DELETE FROM mcp_servers WHERE name=$1`, fofaMCPName)
	if err := d.seedBuiltins(); err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, found := readFofaMCP(t, d); found {
		t.Fatal("deleted preset came back on restart")
	}

	reset()
	if _, err := d.Exec(`
CREATE OR REPLACE FUNCTION test_reject_fofa_marker() RETURNS trigger AS $$
BEGIN
	IF NEW.key = 'fofa_mcp_seeded_v1' THEN RAISE EXCEPTION 'marker write rejected'; END IF;
	RETURN NEW;
END $$ LANGUAGE plpgsql;
CREATE TRIGGER test_reject_fofa_marker BEFORE INSERT OR UPDATE ON settings
FOR EACH ROW EXECUTE FUNCTION test_reject_fofa_marker();`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupExec(t, d, `DROP TRIGGER IF EXISTS test_reject_fofa_marker ON settings`)
		cleanupExec(t, d, `DROP FUNCTION IF EXISTS test_reject_fofa_marker()`)
	})
	if err := d.seedFofaMCP(); err == nil || !strings.Contains(err.Error(), "write marker") {
		t.Fatalf("err=%v, want marker write error", err)
	}
	if _, _, _, _, found := readFofaMCP(t, d); found {
		t.Fatal("preset left behind without its marker")
	}
}
