package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

const agentVersion = "1.3.1"
const agentExeSHA256 = "a7ef5e539fb97287a35eb9ed49d3803b4d6bd705bc4106eb28617229f9be679e"
const probeTimeout = 4 * time.Second
const maxAgentOutput = 8 * 1024

type cappedOutput struct{ bytes.Buffer }

func (b *cappedOutput) Write(p []byte) (int, error) {
	if b.Len()+len(p) > maxAgentOutput {
		return 0, errors.New("agent_output_limit")
	}
	return b.Buffer.Write(p)
}

func verifiedAgent(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != 4037120 {
		return false
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, 4037121))
	return err == nil && n == 4037120 && hex.EncodeToString(h.Sum(nil)) == agentExeSHA256
}

func agentProbe(ctx context.Context, path string) bool {
	if !verifiedAgent(path) {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	return agentCommand(ctx, path, "version") && agentCommand(ctx, path, "permissions")
}

// This is a two-command allowlist, not a general command executor. Neither
// command uses screenshots, reads task data, requests permission, or acts on UI.
func agentCommand(ctx context.Context, path, verb string) bool {
	if verb != "version" && verb != "permissions" {
		return false
	}
	cmd := exec.CommandContext(ctx, path, verb)
	cmd.Dir = filepath.Dir(path)
	cmd.WaitDelay = 250 * time.Millisecond
	cmd.Env = []string{}
	for _, key := range []string{"SystemRoot", "WINDIR", "USERPROFILE", "LOCALAPPDATA", "APPDATA", "TEMP", "TMP"} {
		if val, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+val)
		}
	}
	configureAgentProcess(cmd)
	var out cappedOutput
	cmd.Stdout, cmd.Stderr = &out, io.Discard
	if cmd.Run() != nil {
		return false
	}
	return validAgentResponse(verb, out.Bytes())
}

func validAgentResponse(verb string, output []byte) bool {
	var r struct {
		OK      bool   `json:"ok"`
		Command string `json:"command"`
		Data    struct {
			OS            string `json:"os"`
			Target        string `json:"target"`
			Version       string `json:"version"`
			Accessibility struct {
				State string `json:"state"`
			} `json:"accessibility"`
		} `json:"data"`
	}
	if json.Unmarshal(output, &r) != nil || !r.OK || r.Command != verb {
		return false
	}
	switch verb {
	case "version":
		return r.Data.OS == "windows" && r.Data.Target == "x86_64" && r.Data.Version == agentVersion
	case "permissions":
		return r.Data.Accessibility.State == "granted"
	default:
		return false
	}
}
