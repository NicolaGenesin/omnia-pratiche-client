package praticademo

import (
	"errors"
	"os"
	"path/filepath"
	"time"
)

const (
	demoLogName     = "pratica-demo.log"
	demoLogPrevious = "pratica-demo.previous.log"
	demoLogExplorer = `%APPDATA%\OmniaStep2\` + demoLogName
	demoLogLimit    = 128 << 10
)

type demoEvent string

// The only text accepted by this logger is a fixed code. Never render an
// error, helper result, dashboard reply, token, or form value into the log.
var demoLogMessages = map[demoEvent]string{
	"startup":                 "Avvio manuale della prova Richiesta #5.",
	"instance_unavailable":    "Lock del companion non disponibile; potrebbe esserci un'altra istanza.",
	"local_guard_blocked":     "Sessione Windows interattiva non verificata oppure HALT attivo; nessuna nuova scrittura.",
	"helper_ready":            "Componente UI Automation verificato.",
	"helper_invalid":          "Componente UI Automation integrato non disponibile; usare lo ZIP ufficiale di omnia-step2.exe.",
	"station_token_ready":     "Formato del token di postazione verificato localmente.",
	"station_token_missing":   "File del token di postazione mancante o non accessibile.",
	"station_token_invalid":   "File del token di postazione illeggibile o non valido.",
	"temp_unavailable":        "Cartella di lavoro temporanea non disponibile.",
	"consent_waiting":         "In attesa della conferma Windows per l'ambiente DEMO.",
	"consent_declined":        "Conferma non concessa; nessuna richiesta alla dashboard.",
	"consent_accepted":        "Conferma Windows concessa; attesa dell'avvio esplicito dalla dashboard.",
	"starting":                "Avvio dell'ascolto HTTPS della dashboard.",
	"waiting_dashboard":       "Prova predisposta; attendere Avvia prova reale in dashboard.",
	"dashboard_queued":        "La dashboard ha messo in coda la prova.",
	"dashboard_none":          "Nessuna prova disponibile per questa postazione.",
	"dashboard_leased":        "La dashboard indica un job già ritirato.",
	"dashboard_writing":       "La dashboard indica una scrittura già autorizzata.",
	"dashboard_verified":      "La dashboard indica una prova già verificata.",
	"dashboard_no_change":     "La dashboard indica una prova conclusa senza modifiche.",
	"dashboard_uncertain":     "La dashboard indica un esito incerto; non ripetere la prova.",
	"dashboard_expired":       "La dashboard indica una prova scaduta.",
	"checking_window":         "Controllo della finestra di Buffetti e della bozza DEMO.",
	"inventory_failed":        "Lettura dell'elenco finestre non riuscita.",
	"window_not_found":        "Nessuna finestra di Buffetti Pratica riconosciuta.",
	"window_ambiguous":        "Più finestre di Buffetti Pratica; lasciare aperta solo la bozza DEMO.",
	"window_unavailable":      "Finestra non accessibile, nascosta, ridotta a icona o non più verificabile.",
	"snapshot_failed":         "Lettura completa e identificazione della maschera non confermate.",
	"wrong_form":              "Maschera Passaggio di proprietà non riconosciuta.",
	"standby_unverified":      "Spunta Standby non verificata in modo univoco.",
	"field_unavailable":       "Campo di testo richiesto non univoco, non modificabile o non verificabile.",
	"field_unreadable":        "Valore corrente del campo non leggibile con certezza.",
	"field_not_empty":         "Il campo richiesto non è vuoto; nessuna sovrascrittura.",
	"ready_to_claim":          "Maschera, Standby e campo vuoto verificati; attesa della conferma della coda.",
	"preflight_timeout":       "Tempo scaduto per i controlli della bozza; job non ritirato.",
	"listen_timeout":          "Tempo di ascolto terminato senza ritirare un job.",
	"listen_failed":           "Ascolto della dashboard non confermato; nessun tentativo di compilazione.",
	"listen_recovered":        "Ascolto della dashboard ripristinato dopo un errore.",
	"dashboard_unreachable":   "Connessione alla dashboard interrotta o scaduta.",
	"dashboard_denied":        "Richiesta non accettata dalla dashboard; verificare release, rete e postazione.",
	"dashboard_invalid_reply": "Risposta della dashboard non valida o non confermata.",
	"claim_requested":         "Richiesto il ritiro del job #5.",
	"claim_failed":            "Ritiro del job non confermato; non verrà ritentato.",
	"claim_empty":             "Nessun job disponibile al momento del ritiro.",
	"claim_accepted":          "Job #5 ritirato; verifica locale prima dell'intenzione di scrittura.",
	"claim_field_changed":     "Il campo del job non coincide con quello preparato nella bozza.",
	"intent_check_failed":     "Identità della finestra o durata residua del job non confermata.",
	"intent_requested":        "Richiesta alla dashboard la registrazione dell'intenzione di scrittura.",
	"intent_unconfirmed":      "Intenzione di scrittura non confermata; nessuna scrittura.",
	"intent_accepted":         "Intenzione di scrittura confermata dalla dashboard.",
	"write_recheck":           "Nuovo controllo della bozza, di Standby e del campo vuoto prima della scrittura.",
	"write_permit_expired":    "Tempo residuo dell'autorizzazione insufficiente.",
	"write_not_sent":          "La scrittura UI Automation non è stata inviata.",
	"write_started":           "Unico tentativo di scrittura UI Automation; nessun nuovo tentativo automatico.",
	"write_returned":          "Comando di scrittura terminato; la rilettura è necessaria.",
	"write_unconfirmed":       "Comando di scrittura non confermato; la rilettura è necessaria.",
	"readback_started":        "Rilettura con una nuova istantanea UI Automation, senza immagini.",
	"readback_verified":       "Rilettura corrispondente; nessun salvataggio o invio.",
	"readback_unconfirmed":    "Impossibile confermare la rilettura; non ripetere la prova.",
	"finish_verified":         "Invio dell'esito alla dashboard: scrittura riletta e verificata.",
	"finish_no_change":        "Invio dell'esito alla dashboard: nessuna modifica.",
	"finish_uncertain":        "Invio dell'esito alla dashboard: esito incerto; non ripetere la prova.",
	"finish_unconfirmed":      "Registrazione dell'esito non confermata dalla dashboard; non ripetere la prova.",
	"finish_accepted":         "Registrazione dell'esito confermata dalla dashboard.",
	"run_ended":               "Sessione della prova terminata.",
}

type demoLog struct {
	dir    string
	failed bool
}

func startDemoLog(dir string) (*demoLog, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	log := &demoLog{dir: dir}
	return log, log.record("startup")
}

func (l *demoLog) record(code demoEvent) error {
	text, ok := demoLogMessages[code]
	if !ok {
		l.failed = true
		return errors.New("demo log code invalid")
	}
	line := time.Now().Format("2006-01-02T15:04:05.000Z07:00") + " [" + string(code) + "] " + text + "\r\n"
	err := l.append(line)
	l.failed = l.failed || err != nil
	return err
}

func (l *demoLog) note(code demoEvent) { _ = l.record(code) }

func (l *demoLog) append(line string) error {
	unlock, err := lockDemoLog(l.dir)
	if err != nil {
		return err
	}
	defer unlock()
	path := filepath.Join(l.dir, demoLogName)
	previous := filepath.Join(l.dir, demoLogPrevious)
	info, err := os.Lstat(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if info != nil {
		if !info.Mode().IsRegular() {
			return errors.New("invalid demo log file")
		}
		if info.Size()+int64(len(line)) > demoLogLimit {
			// If a previous file exceeds our normal cap, do not retain it.
			if info.Size() > demoLogLimit {
				err = os.Remove(path)
			} else {
				err = os.Rename(path, previous)
			}
			if err != nil {
				return err
			}
		}
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0600)
	if err != nil {
		return err
	}
	if _, err = f.WriteString(line); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func (l *demoLog) networkError(err error) {
	switch {
	case errors.Is(err, errDemoUnreachable):
		l.note("dashboard_unreachable")
	case errors.Is(err, errDemoDenied):
		l.note("dashboard_denied")
	default:
		l.note("dashboard_invalid_reply")
	}
}
