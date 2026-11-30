package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"unicode"

	"omnia-step2-client/internal/praticademo"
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

func start() error {
	fs := flag.NewFlagSet("omnia-step2", flag.ContinueOnError)
	conf := fs.String("config", "", "path to companion JSON configuration")
	showVersion := fs.Bool("version", false, "print the companion version and exit")
	demo := fs.Bool("demo", false, "listen for the attended Pratica demo on pc-demo")
	verifyStandby := fs.Bool("verify-standby", false, "verify Pratica Standby locally without writing or connecting to Omnia")
	uiaLicense := fs.Bool("uia-license", false, "print the embedded UI Automation component license")
	check := fs.Bool("check", false, "check local configuration and readiness without contacting Omnia")
	gui := fs.Bool("gui", false, "open the Windows release picker and polling settings")
	launch := fs.Bool("launch", false, "run the selected local release")
	importRelease := fs.String("import-release", "", "import a local release ZIP")
	listReleases := fs.Bool("list-releases", false, "list local releases and selection")
	selectRelease := fs.String("select-release", "", "select local release for the next start")
	rollbackRelease := fs.Bool("rollback-release", false, "select the previous local release")
	if err := fs.Parse(os.Args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return errors.New("invalid_arguments")
	}
	if fs.NArg() != 0 {
		return errors.New("unexpected_arguments")
	}
	modes := 0
	for _, active := range []bool{*demo, *verifyStandby, *uiaLicense, *check, *showVersion, *gui, *launch, *listReleases, *rollbackRelease, *importRelease != "", *selectRelease != ""} {
		if active {
			modes++
		}
	}
	if modes > 1 {
		return errors.New("conflicting_modes")
	}
	if *showVersion {
		fmt.Println(version)
		return nil
	}
	if *demo || *verifyStandby || *uiaLicense {
		if *conf != "" {
			return errors.New("config_not_used_for_pratica_commands")
		}
		var result string
		var err error
		switch {
		case *demo:
			fmt.Println(`Omnia Step 2 · Prova reale #5 · Log: %APPDATA%\OmniaStep2\pratica-demo.log`)
			result, err = praticademo.RunDemo(func(dir string) (func(), error) {
				lock, err := lockInstance(dir)
				if err != nil {
					return nil, err
				}
				return func() { _ = lock.Close() }, nil
			}, func(dir string) bool { return !halted(dir) && sessionReason() == "none" })
		case *verifyStandby:
			result, err = praticademo.VerifyStandby()
		default:
			result, err = praticademo.License()
		}
		if result != "" {
			fmt.Println(result)
		}
		return err
	}
	if *conf == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return errors.New("default_config_path_unavailable")
		}
		*conf = filepath.Join(base, "OmniaStep2", "companion.json")
	}
	if *gui || *launch || *listReleases || *rollbackRelease || *importRelease != "" || *selectRelease != "" {
		store, err := newReleaseStore(*conf)
		if err != nil {
			return err
		}
		switch {
		case *gui:
			return showReleaseGUI(store, *conf)
		case *launch:
			return store.launch(*conf)
		case *rollbackRelease:
			return store.rollback()
		case *selectRelease != "":
			return store.choose(*selectRelease)
		case *importRelease != "":
			v, e := store.install(*importRelease)
			if e == nil {
				fmt.Println(v)
			}
			return e
		default:
			versions, e := store.versions()
			if e != nil {
				return e
			}
			s, e := store.selection()
			if e != nil {
				return e
			}
			fmt.Printf("selected=%s previous=%s\n", s.Selected, s.Previous)
			for _, v := range versions {
				fmt.Println(v)
			}
			return nil
		}
	}
	cfg, err := loadConfig(*conf)
	if err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	w := worker{cfg: cfg, session: sessionReason, probe: agentProbe}
	// Validate credentials before any session probe or network operation. A
	// valid -check remains safe to run alongside an active worker.
	token, tokenErr := readToken(cfg.TokenFile)
	if errors.Is(tokenErr, errTokenMissing) {
		tokenErr = &missingStationToken{path: cfg.TokenFile}
	}
	if *check && tokenErr == nil {
		state, reason := w.availability(ctx)
		fmt.Printf("state=%s reason=%s\n", state, reason)
		return nil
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
	w.log = slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	if tokenErr != nil {
		w.log.Error("startup_failed", "code", tokenErr.Error(), "version", version)
		return tokenErr
	}
	client := httpClient()
	defer client.CloseIdleConnections()
	w.api = api{cfg.endpoint, token, client}
	w.log.Info("companion_started", "mode", cfg.Mode, "version", version)
	w.run(ctx)
	w.log.Info("companion_stopped")
	return nil
}
