package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
)

var version = "dev"

const logLimit = 4 * 1024 * 1024

type rotatingLog struct {
	path string
	f    *os.File
	size int64
}

func (l *rotatingLog) open() error {
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		f.Close()
		return errors.New("log_file")
	}
	l.f, l.size = f, info.Size()
	return nil
}
func (l *rotatingLog) Write(p []byte) (int, error) {
	if l.f == nil {
		if err := l.open(); err != nil {
			return 0, err
		}
	}
	if l.size+int64(len(p)) > logLimit {
		l.f.Close()
		l.f = nil
		if err := os.Remove(l.path + ".1"); err != nil && !errors.Is(err, os.ErrNotExist) {
			return 0, err
		}
		if err := os.Rename(l.path, l.path+".1"); err != nil {
			return 0, err
		}
		if err := l.open(); err != nil {
			return 0, err
		}
	}
	n, err := l.f.Write(p)
	l.size += int64(n)
	return n, err
}
func (l *rotatingLog) close() {
	if l.f != nil {
		l.f.Close()
	}
}

func main() {
	if err := start(); err != nil {
		fmt.Fprintln(os.Stderr, "omnia-step2:", err)
		os.Exit(1)
	}
}

func start() error {
	fs := flag.NewFlagSet("omnia-step2", flag.ContinueOnError)
	conf := fs.String("config", "", "path to companion JSON configuration")
	showVersion := fs.Bool("version", false, "print the companion version and exit")
	check := fs.Bool("check", false, "check local configuration and readiness without contacting Omnia")
	if err := fs.Parse(os.Args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return errors.New("invalid_arguments")
	}
	if fs.NArg() != 0 {
		return errors.New("unexpected_arguments")
	}
	if *showVersion {
		fmt.Println(version)
		return nil
	}
	if *conf == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return errors.New("default_config_path_unavailable")
		}
		*conf = filepath.Join(base, "OmniaStep2", "companion.json")
	}
	cfg, err := loadConfig(*conf)
	if err != nil {
		return err
	}
	token, err := readToken(cfg.TokenFile)
	if err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	w := worker{cfg: cfg, session: sessionReason, probe: agentProbe}
	if *check {
		state, reason := w.availability(ctx)
		fmt.Printf("state=%s reason=%s\n", state, reason)
		return nil
	}
	lock, err := lockInstance(cfg.dir)
	if err != nil {
		return err
	}
	defer lock.Close()
	logs := &rotatingLog{path: filepath.Join(cfg.dir, "companion.jsonl")}
	if logs.open() != nil {
		return errors.New("log_open")
	}
	defer logs.close()
	w.log = slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	client := httpClient()
	defer client.CloseIdleConnections()
	w.api = api{cfg.endpoint, token, client}
	w.log.Info("companion_started", "mode", cfg.Mode, "version", version)
	w.run(ctx)
	w.log.Info("companion_stopped")
	return nil
}
