//go:build windows && amd64

package main

import (
	"context"

	"omnia-step2-client/internal/praticademo"
)

const (
	liveDiagnosticID         = 108
	liveDiagnosticTimerID    = 109
	liveDiagnosticStartLabel = "Avvia diagnostica live (DEMO)"
	liveDiagnosticStopLabel  = "Stop diagnostica live"

	diagnosticConfig diagnosticEnd = "config"
	diagnosticToken  diagnosticEnd = "token"
	diagnosticBusy   diagnosticEnd = "busy"
)

func runStationDiagnostic(ctx context.Context, configPath string, opened func()) diagnosticResult {
	cfg, err := loadConfig(configPath)
	if err != nil || cfg.Mode != "pratica_demo" {
		return diagnosticResult{end: diagnosticConfig}
	}
	token, err := readToken(cfg.TokenFile)
	if err != nil {
		return diagnosticResult{end: diagnosticToken}
	}
	if ctx.Err() != nil {
		return diagnosticResult{end: diagnosticStopped}
	}
	// Use the very same lock as the bare worker. Hold it until the final
	// best-effort purge completes, not merely until observation stops.
	lock, err := lockInstance(cfg.dir)
	if err != nil {
		return diagnosticResult{end: diagnosticBusy}
	}
	defer lock.Close()
	client := httpClient()
	defer client.CloseIdleConnections()
	opt := defaultDiagnosticOptions()
	opt.onOpened = opened
	return runDiagnostic(ctx, api{cfg.endpoint, token, client}, praticademo.CaptureDiagnostic, func() diagnosticEnd {
		if halted(cfg.dir) {
			return diagnosticHalted
		}
		if sessionReason() != "none" {
			return diagnosticLocked
		}
		return ""
	}, opt)
}

func (g *releaseWindow) toggleLiveDiagnostic() {
	if g.liveDone != nil {
		g.stopLiveDiagnostic()
		return
	}
	if g.probeDone != nil {
		return
	}
	if g.prompt("Avviare la diagnostica live? Conferma solo se Pratica è nell’ambiente DEMO con dati esclusivamente fittizi, la finestra è aperta e Windows resta sbloccato.\n\nPer al massimo 5 minuti saranno inviati al VPS lo stato e, solo quando cambia, la struttura numerica delle finestre di Pratica. Nessun testo libero, valore, screenshot o modifica in Pratica. Puoi fermare la sessione in ogni momento.", 0x24|0x100) != 6 {
		return // MB_YESNO, default No
	}
	if timer, _, _ := setTimer.Call(g.window, liveDiagnosticTimerID, 150, 0); timer == 0 {
		g.setPollText(g.liveStatus, "Impossibile avviare la diagnostica live.")
		return
	}
	ctx, cancel := context.WithTimeoutCause(context.Background(), diagnosticLifetime, diagnosticExpired)
	result := make(chan diagnosticResult, 1)
	g.liveDone, g.liveCancel = result, cancel
	opened := make(chan struct{}, 1)
	g.liveOpened = opened
	// Avoid modal version dialogs that would make Stop inaccessible.
	for _, control := range [...]uintptr{g.probeButton, g.importBtn, g.chooseBtn, g.rollbackBtn} {
		if enabled, _, _ := isWindowEnabled.Call(control); enabled != 0 {
			g.liveDisabled = append(g.liveDisabled, control)
			enableWindow.Call(control, 0)
		}
	}
	g.setPollText(g.liveButton, liveDiagnosticStopLabel)
	g.setPollText(g.liveStatus, "Sessione live richiesta…")
	path := g.configPath
	go func() { result <- runStationDiagnostic(ctx, path, func() { opened <- struct{}{} }) }()
}

func (g *releaseWindow) stopLiveDiagnostic() {
	if g.liveCancel != nil {
		g.liveCancel()
		g.liveOpened = nil
		enableWindow.Call(g.liveButton, 0)
		g.setPollText(g.liveStatus, "Arresto richiesto…")
	}
}

func (g *releaseWindow) finishLiveDiagnostic() {
	select {
	case <-g.liveOpened:
		g.liveOpened = nil
		g.setPollText(g.liveStatus, "Sessione live attiva · sola lettura")
	default:
	}
	select {
	case result := <-g.liveDone:
		g.liveCancel()
		g.liveCancel, g.liveDone = nil, nil
		g.liveOpened = nil
		killTimer.Call(g.window, liveDiagnosticTimerID)
		if g.liveClosing {
			g.applyPoll()
			destroyWindow.Call(g.window)
			return
		}
		for _, control := range g.liveDisabled {
			enableWindow.Call(control, 1)
		}
		g.liveDisabled = nil
		enableWindow.Call(g.liveButton, 1)
		g.setPollText(g.liveButton, liveDiagnosticStartLabel)
		g.setPollText(g.liveStatus, diagnosticStatusText(result))
	default:
	}
}

func diagnosticStatusText(result diagnosticResult) string {
	if result.purgeUnconfirmed {
		return "Sessione chiusa qui; rimozione non confermata."
	}
	switch result.end {
	case diagnosticConfig:
		return "Serve companion.json in modalità pratica_demo."
	case diagnosticToken:
		return "Token assente o non valido. Verifica nella dashboard privata."
	case diagnosticBusy:
		return "Postazione occupata: ferma il worker con Ctrl+C o chiudi l’altra diagnostica."
	case diagnosticHalted:
		return "Diagnostica interrotta da HALT."
	case diagnosticLocked:
		return "Sessione Windows bloccata o non disponibile."
	case diagnosticExpired:
		return "Tempo scaduto; la sessione non riparte da sola."
	case diagnosticStopped:
		return "Diagnostica live fermata."
	default:
		return "Diagnostica chiusa: comunicazione non confermata."
	}
}
