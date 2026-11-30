package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const apiPath = "/api/step2/client"
const maxConfig = 16 * 1024

var bearerPattern = regexp.MustCompile(`^om2_[A-Za-z0-9_-]{43}$`)
var errTokenMissing = errors.New("token_missing")

type fileConfig struct {
	Origin       string  `json:"origin"`
	Mode         string  `json:"mode"`
	TokenFile    string  `json:"token_file"`
	AgentDesktop string  `json:"agent_desktop"`
	PollSeconds  float64 `json:"poll_seconds"`
}

type config struct {
	fileConfig
	endpoint string
	poll     time.Duration
	dir      string
}

func smallFile(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("invalid_file")
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, errors.New("invalid_file")
	}
	return data, nil
}

func loadConfig(path string) (config, error) {
	abs, err := filepath.Abs(path)
	if err != nil || !localPath(abs) {
		return config{}, errors.New("config_path")
	}
	data, err := smallFile(abs, maxConfig)
	if err != nil {
		return config{}, errors.New("config_read")
	}
	cfg := config{dir: filepath.Dir(abs)}
	data = bytes.TrimPrefix(data, []byte("\ufeff"))
	if !objectKeys(data, false, "origin", "mode", "token_file", "agent_desktop", "poll_seconds") || json.Unmarshal(data, &cfg.fileConfig) != nil {
		return config{}, errors.New("config_json")
	}
	u, err := url.Parse(cfg.Origin)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || strings.Contains(cfg.Origin, "#") || (u.EscapedPath() != "" && u.EscapedPath() != "/") {
		return config{}, errors.New("https_origin_required")
	}
	u.Path = apiPath
	cfg.endpoint = u.String()
	switch cfg.Mode {
	case "":
		cfg.Mode = "monitor"
	case "monitor", "synthetic", "pratica_demo":
	default:
		return config{}, errors.New("unsupported_mode")
	}
	if cfg.TokenFile == "" {
		cfg.TokenFile = filepath.Join(cfg.dir, "station.token")
	}
	if !localPath(cfg.TokenFile) {
		return config{}, errors.New("token_path_must_be_local_absolute")
	}
	if cfg.AgentDesktop != "" && (!localPath(cfg.AgentDesktop) || !strings.EqualFold(filepath.Base(cfg.AgentDesktop), "agent-desktop.exe")) {
		return config{}, errors.New("invalid_agent_path")
	}
	if cfg.PollSeconds == 0 {
		cfg.PollSeconds = pollDefault.Seconds()
	}
	cfg.poll, err = pollDuration(cfg.PollSeconds)
	if err != nil {
		return config{}, err
	}
	return cfg, nil
}

func readToken(path string) (string, error) {
	data, err := smallFile(path, 4096)
	if errors.Is(err, os.ErrNotExist) {
		return "", errTokenMissing
	}
	if err != nil {
		return "", errors.New("token_read")
	}
	token := strings.TrimSpace(strings.TrimPrefix(string(data), "\ufeff"))
	if token == "" {
		return "", errTokenMissing
	}
	if !bearerPattern.MatchString(token) {
		return "", errors.New("invalid_token_format")
	}
	return token, nil
}

func halted(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, "HALT"))
	return !errors.Is(err, os.ErrNotExist)
}
