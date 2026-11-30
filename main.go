package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"unicode"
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
		fmt.Fprintf(os.Stderr, "omnia-step2 %s: %v\n", version, err)
		var missing *missingStationToken
		if errors.As(err, &missing) {
			printTokenSetup(os.Stderr, missing.path)
		}
		os.Exit(1)
	}
}

type missingStationToken struct{ path string }

func (*missingStationToken) Error() string { return errTokenMissing.Error() }
func (*missingStationToken) Unwrap() error { return errTokenMissing }

func printTokenSetup(out io.Writer, path string) {
	// The path is shown only in the local terminal, not in structured logs.
	path = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return '\uFFFD'
		}
		return r
	}, path)
	fmt.Fprintln(out, "Per configurare il token della postazione:")
	fmt.Fprintln(out, "1. Accedi alla dashboard privata della VPS e apri «Step 2 · Token postazioni Windows».")
	fmt.Fprintln(out, "2. Copia il token della tua postazione. Salvalo come unica riga in un file di testo UTF-8 qui:")
	fmt.Fprintln(out, "   "+path)
	fmt.Fprintln(out, "   Se la cartella non esiste, creala.")
	fmt.Fprintln(out, "   In Blocco note, scegli «Tutti i file» per non aggiungere .txt. Non incollare il token nel terminale.")
	fmt.Fprintln(out, "3. Esegui di nuovo il comando di avvio manuale del companion.")
}

// parseCLI deliberately accepts exactly the documented spellings.
func parseCLI(args []string) (bool, error) {
	if len(args) == 0 {
		return false, nil
	}
	if len(args) == 1 && args[0] == "-gui" {
		return true, nil
	}
	return false, errors.New(`invalid_arguments: usa .\omnia-step2.exe oppure .\omnia-step2.exe -gui`)
}

func start() error {
	gui, err := parseCLI(os.Args[1:])
	if err != nil {
		return err
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return errors.New("default_config_path_unavailable")
	}
	conf := filepath.Join(base, "OmniaStep2", "companion.json")
	if gui {
		store, err := newReleaseStore(conf)
		if err != nil {
			return err
		}
		return showReleaseGUI(store, conf)
	}
	cfg, err := loadConfig(conf)
	if err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	w := worker{cfg: cfg, session: sessionReason, probe: agentProbe}
	// Validate credentials before any session probe or network operation.
	token, tokenErr := readToken(cfg.TokenFile)
	if errors.Is(tokenErr, errTokenMissing) {
		tokenErr = &missingStationToken{path: cfg.TokenFile}
	}
	lock, err := lockInstance(cfg.dir)
	if err != nil {
		if tokenErr != nil {
			return tokenErr
		}
		return err
	}
	defer lock.Close()
	logs := &rotatingLog{path: filepath.Join(cfg.dir, "companion.jsonl")}
	if logs.open() != nil {
		if tokenErr != nil {
			return errors.Join(tokenErr, errors.New("log_open"))
		}
		return errors.New("log_open")
	}
	defer logs.close()
	// Keep the foreground PowerShell process informed, even if the optional
	// persistence of a subsequent log line fails.
	w.log = slog.New(slog.NewMultiHandler(
		slog.NewTextHandler(os.Stdout, nil),
		slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}),
	))
	if tokenErr != nil {
		w.log.Error("startup_failed", "code", tokenErr.Error(), "version", version)
		return tokenErr
	}
	client := httpClient()
	defer client.CloseIdleConnections()
	w.api = api{cfg.endpoint, token, client}
	w.log.Info("companion_started", "mode", cfg.Mode, "version", version)
	if cfg.Mode == "pratica_demo" {
		w.runPratica(ctx)
	} else {
		w.run(ctx)
	}
	w.log.Info("companion_stopped")
	return nil
}
