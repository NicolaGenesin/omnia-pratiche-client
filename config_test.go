package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestConfig(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "companion.json")
	write := func(v any) {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, append([]byte{0xef, 0xbb, 0xbf}, b...), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(map[string]any{"origin": "https://omnia.test:444/"})
	c, err := loadConfig(file)
	if err != nil || c.endpoint != "https://omnia.test:444"+apiPath || c.Mode != "monitor" || c.TokenFile != filepath.Join(dir, "station.token") {
		t.Fatalf("default monitor config failed: %v", err)
	}
	write(map[string]any{"origin": "https://omnia.test", "mode": "pratica_demo", "poll_seconds": 2})
	if c, err = loadConfig(file); err != nil || c.Mode != "pratica_demo" || c.poll != 2*time.Second || c.TokenFile != filepath.Join(dir, "station.token") {
		t.Fatalf("explicit real mode config failed: %v", err)
	}
	for _, bad := range []string{
		`{"origin":"https://omnia.test","mode":"monitor","mode":"pratica_demo"}`,
		`{"origin":"https://omnia.test","Mode":"pratica_demo"}`,
	} {
		if err := os.WriteFile(file, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadConfig(file); err == nil {
			t.Fatal("accepted ambiguous opt-in")
		}
	}
	for _, want := range []time.Duration{500 * time.Millisecond, time.Second, 1500 * time.Millisecond, 30 * time.Second} {
		write(map[string]any{"origin": "https://omnia.test", "poll_seconds": want.Seconds()})
		if c, err = loadConfig(file); err != nil || c.poll != want {
			t.Fatalf("poll duration %s: %s, %v", want, c.poll, err)
		}
	}
	for _, update := range []map[string]any{
		{"origin": "http://omnia.test"}, {"origin": "https://token@omnia.test"}, {"origin": "https://omnia.test/api/step2/client"}, {"origin": "https://omnia.test?"}, {"origin": "https://omnia.test#"},
		{"mode": "production"}, {"poll_seconds": 0.49}, {"poll_seconds": 1.25}, {"poll_seconds": 30.5}, {"station_token": "bad"}, {"agent_desktop": "agent-desktop.exe"}, {"token_file": "../station.token"},
	} {
		m := map[string]any{"origin": "https://omnia.test"}
		for k, v := range update {
			m[k] = v
		}
		write(m)
		if _, err := loadConfig(file); err == nil {
			t.Fatalf("accepted invalid config: %v", m)
		}
	}
}

func TestTokenFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "station.token")
	for _, c := range []struct {
		raw   string
		valid bool
	}{
		{"\ufeff" + testStationToken + "\r\n", true}, {"\r\n", false}, {"one\ntwo", false}, {"one two", false},
		{"om3_" + testStationToken[4:], false}, {testStationToken + "=", false}, {testStationToken[:len(testStationToken)-1], false},
	} {
		if err := os.WriteFile(file, []byte(c.raw), 0600); err != nil {
			t.Fatal(err)
		}
		tok, err := readToken(file)
		if (err == nil) != c.valid || c.valid && tok != testStationToken {
			t.Fatal("incorrect token file result")
		}
	}
}

func TestAgentOutput(t *testing.T) {
	if !validAgentResponse("version", []byte(`{"ok":true,"command":"version","data":{"os":"windows","target":"x86_64","version":"1.3.1"}}`)) {
		t.Fatal("failed pinned version envelope")
	}
	if !validAgentResponse("permissions", []byte(`{"ok":true,"command":"permissions","data":{"accessibility":{"state":"granted"}}}`)) {
		t.Fatal("failed granted envelope")
	}
	for _, sample := range []string{
		`{"ok":true,"command":"permissions","data":{"accessibility":{"state":"denied"}}}`,
		`{"ok":false,"command":"permissions","data":{"accessibility":{"state":"granted"}}}`,
		`{"ok":true,"command":"snapshot","data":{"accessibility":{"state":"granted"}}}`,
	} {
		if validAgentResponse("permissions", []byte(sample)) {
			t.Fatal("accepted unsafe envelope")
		}
	}
}
