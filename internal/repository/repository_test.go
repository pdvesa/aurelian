package repository

import (
	"aurelian/config"
	"testing"
	"time"
)

/* HELPERS */

// testConfig returns a valid config; tests change the fields they care about.
func testConfig() config.Config {
	return config.Config{
		DB: config.DBConfig{
			Address: "127.0.0.1", Port: 5432, User: "u", Password: "pass", Name: "db",
		},
		HTTP: config.HTTPConfig{Timeout: 10 * time.Second},
	}
}

/* TESTS */

// limits are hardcoded for now in the repo so this violently notifies if those get changed
// except for statement timeout which gets built from env, also hardcoded here
func TestPoolConfigSetsFixedLimits(t *testing.T) {
	pc, err := poolConfig(testConfig())
	if err != nil {
		t.Fatalf("poolConfig: %v", err)
	}

	// Literals on purpose: changing a limit must make this test fail (D15).
	if pc.MaxConns != 10 {
		t.Errorf("MaxConns = %d, want 10", pc.MaxConns)
	}
	if pc.MaxConnIdleTime != 5*time.Minute {
		t.Errorf("MaxConnIdleTime = %v, want 5m", pc.MaxConnIdleTime)
	}
	if pc.MaxConnLifetime != time.Hour {
		t.Errorf("MaxConnLifetime = %v, want 1h", pc.MaxConnLifetime)
	}
	if pc.ConnConfig.ConnectTimeout != 5*time.Second {
		t.Errorf("ConnectTimeout = %v, want 5s", pc.ConnConfig.ConnectTimeout)
	}
	if pc.ConnConfig.RuntimeParams["statement_timeout"] != "15000" {
		t.Errorf("StatementTimeout = %v, want 15000 (15s)", pc.ConnConfig.RuntimeParams["statement_timeout"])
	}
}
