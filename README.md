# Omnia Step 2 Windows companion

A Windows x64 executable for outbound HTTPS station monitoring and an explicitly enabled **synthetic connectivity check**. The normal import ZIP contains one executable. No Go, Python, Node, Windows SSH, inbound port, service, or screenshot tool is required on the station. The companion does not modify Pratica/Buffetti. The optional demo ZIP includes a separate read-only Standby verifier.

**Per ora il companion si avvia solo a mano.** Non registrare attività pianificate o servizi e non eseguire `windows/install-logon-task.ps1`. L'avvio automatico all'accensione o all'accesso a Windows resta disattivato fino alla verifica del comportamento e al via libera dell'operatore.

## Install and configure

Use a signed-in, non-elevated Windows x64 desktop user on a supported Windows 10/11 version. Use a private, local directory owned by that user; do not allow other users to modify the executable, helper directory, configuration, or token. Download the Windows x64 ZIP only from this repository's official Releases page, then extract `omnia-step2.exe` to a stable path such as `%LOCALAPPDATA%\OmniaStep2\omnia-step2.exe`. The pilot build isn't signed; follow the organization's code-signing and application-control rules rather than bypassing them.

Create `%APPDATA%\OmniaStep2\companion.json` from `companion.example.json`. Set `origin` to the approved **HTTPS origin only**, e.g. `https://staging-omnia.example.org`, without a path, query, or credentials. The executable always posts to `/api/step2/client`. It rejects redirects (including same-host redirects) and uses normal Windows trust for TLS without environment proxies. Use an appropriate test station and scoped token, not a production credential for the demo.

Store the station bearer as the only line of `%APPDATA%\OmniaStep2\station.token` (ASCII/UTF-8); it is `om2_` followed by exactly 43 base64url characters. The token is loaded only at process start and never passed on a command line, passed to the helper, or logged. Apply restrictive Windows ACLs to both the state directory and token. Set `token_file` only if using a different absolute local path. Other keys are `mode` (`monitor` by default), `poll_seconds` (0.5–30 in 0.5 s steps, default 10 on v0.2.2+) and optional `agent_desktop` (absolute path to the pinned executable).

```powershell
$exe = Join-Path $env:LOCALAPPDATA 'OmniaStep2\omnia-step2.exe'
$config = Join-Path $env:APPDATA 'OmniaStep2\companion.json'
& $exe -version
& $exe -config $config -check  # checks locally; no VPS connection
```

### Optional read-only UIA preflight

The companion is standalone for monitoring and synthetic work without UIA. The normal import ZIP does **not** bundle agent-desktop. For the optional Windows UIA permission probe, use only the official Vercel Labs native x64 CLI `agent-desktop` **v1.3.1**. Run the repo's `windows/install-agent-desktop.ps1` from the intended user's PowerShell (optionally pass `-ArchivePath` for offline installation). That script verifies the pinned release archive and executable SHA256 before installation. Add the printed absolute path to `agent_desktop` in JSON (escape backslashes). The companion also verifies the executable SHA256, then can call only `version` and `permissions` without flags. No task data is supplied or read by those calls. A probe failure reports `agent_unavailable`; success shows only the helper and accessibility preflight responded, not that Pratica is ready. Do not weaken endpoint protection or Windows policy if the unsigned helper is blocked. Update the helper only with a coordinated companion revision that repins it.

### Verificare Standby in Buffetti (senza PowerShell)

1. Scarica e **estrai** `omnia-step2-<versione>-windows-amd64-demo.zip`: contiene il companion, il verificatore, `Prova-Richiesta-5.exe` (da v0.2.7), `agent-desktop.exe`, la licenza e il foglio LEGGIMI. Non importare lo ZIP demo nella GUI del companion.
2. Lascia aperta una sola finestra di Buffetti Pratica, anche dietro altre finestre, ma non ridotta a icona. Fai doppio clic su **`Verifica-Standby.exe`** e premi **OK**. Non occorre riavviare o configurare il companion.
3. Aspetta il verdetto e condividi solo quello. Se appare **Standby NON verificato**, non compilare. Il verificatore usa UI Automation in sola lettura: non fa screenshot, non compila, non salva, non invia dati e non legge `station.token`.

### Avviare la compilazione demo in secondo piano (v0.2.11+)

Su `pc-demo` estrai tutto lo ZIP demo e apri **`Prova-Richiesta-5.exe`** nella sessione Windows interattiva. Lascia aperta la sola bozza **Passaggio di proprietà** in ambiente DEMO, con **Standby** spuntato e il campo della prova vuoto. La bozza può stare dietro al browser, ma non ridotta a icona. In dashboard premi **Richiesta #5 → Pratica → Avvia prova reale**. Il job scrive e rilegge al massimo un campo, senza salvare o inviare. **Accoda per Pratica** resta una simulazione e l'ascolto non parte automaticamente con Windows.

**Se non succede nulla:** incolla `%APPDATA%\OmniaStep2\Prova-Richiesta-5.log` nella barra degli indirizzi di Esplora file e premi Invio. Il file si aggiorna durante la prova, a partire dall'avvio, prima dei controlli sul componente e sul token. Chiudilo e riaprilo per vedere le ultime righe. Sono conservati il log corrente e quello precedente, fino a 128 KiB ciascuno. I log non contengono token, valori dei campi, titoli o contenuto delle finestre. In **Richiesta #5 → Pratica** si vedono le fasi ricevute mentre la postazione è connessa e gli esiti registrati dal server. Questa release richiede il supporto `demo_listen_v3` sul server; non ripiega sul protocollo precedente.

### Synthetic connectivity demo

Set `"mode": "synthetic"` explicitly with an authorized test endpoint and test station. Leave `agent_desktop` unset to test connectivity alone. Use a signed-in, unlocked Windows desktop, and issue one synthetic job on the test endpoint with `kind: "synthetic"` and `payload: {"scenario":"connectivity"}`. A successful run emits `started`, `preflight_ok`, `simulated`, `finished`, and then completes with `outcome: simulated`, `code: simulated`. The job does not touch any app or file associated with Pratica. `monitor` never claims a job; even if the helper works, it reports `pratica_unavailable` because Pratica has not been verified. A locked, disconnected or noninteractive session never claims, including in synthetic mode.

Create a `HALT` file beside the configuration to stop claims and prevent new actions on a held lease; it still sends an unavailable heartbeat (reason `configuration`). A call already sent cannot be recalled. This local switch does not modify, disable or supersede server-side or host safety guards. For a full stop, stop the process. A missing heartbeat is not proof the PC is off.

Lease handling is serial. The companion renews before the short synthetic sequence, bounds each request by both its timeout and the lease deadline with a two-second margin, and stops on a stale response (409). After a failure on a known, non-stale lease it waits for expiry before another claim; it never retries an ambiguous job update. The station relies on the server to atomically gate claims and handle expiry/recovery if a claim response was lost. HTTP requests time out in four seconds; the poll backs off up to 60 seconds after failures. Keep station time synchronized.

## Aprire il launcher v0.2.1 o successivo

Sul **PC Windows dove gira il companion**, accedi con lo stesso utente che lo userà e apri **PowerShell** dal menu Start, senza privilegi di amministratore. Non serve cambiare cartella: il comando usa percorsi completi.

Il comando presuppone che il launcher sia in `%LOCALAPPDATA%\OmniaStep2\omnia-step2.exe`, il percorso usato sopra. Se hai ancora la v0.2.0, estrai da uno ZIP ufficiale v0.2.1 o successivo il nuovo `omnia-step2.exe` **una sola volta**, a companion fermo. Se hai salvato il launcher con un nome diverso o usi un altro `companion.json`, modifica i due percorsi qui sotto di conseguenza.

```powershell
$launcher = Join-Path $env:LOCALAPPDATA 'OmniaStep2\omnia-step2.exe'
$config = Join-Path $env:APPDATA 'OmniaStep2\companion.json'
& $launcher -config $config -gui
```

## Importare una release dalla GUI

1. Scarica lo **ZIP Windows x64 senza `-demo` nel nome** da [GitHub Releases](https://github.com/NicolaGenesin/omnia-pratiche-client/releases). Non serve il file `.sha256`.
2. Nella GUI fai clic su **Importa ZIP…**, seleziona lo ZIP **senza estrarlo** e conferma.
3. Seleziona la versione importata e fai clic su **Usa al prossimo avvio**. Non viene avviato o riavviato alcun processo. Per ripristinare la selezione precedente usa **Torna alla precedente**.

Le versioni vengono installate affiancate nella cartella `releases` accanto a `companion.json`. Non occorre sostituire la cartella del launcher; configurazione, token e log restano dove sono.

## Cambiare l’intervallo di polling senza riavvio (v0.2.2 o successiva)

Usa **v0.2.2 o successiva sia per il launcher sia per il companion in esecuzione**. Se stai aggiornando dalla v0.2.1, a companion fermo estrai anche il nuovo `omnia-step2.exe` nel percorso del launcher e avvia manualmente la nuova versione la prima volta.

Apri la GUI con `-gui` usando lo **stesso `-config`** del companion e sposta il cursore **Intervallo di polling**: da **0,5 a 30 secondi**, a passi di **0,5 secondi**. Il valore si salva da solo. Il companion aggiorna anche l'attesa già in corso, senza interrompere il job o la richiesta HTTP in esecuzione e senza anticipare un tentativo già rinviato dopo un errore. Riduci l'intervallo solo se ti serve una risposta più rapida: il valore predefinito resta **10 secondi**.

La GUI salva `poll_seconds` in `poll-settings.json` accanto a `companion.json`, senza riscrivere quest'ultimo. Per tornare al valore di `companion.json`, chiudi la GUI ed elimina `poll-settings.json`. In `companion.jsonl`, cerca `poll_interval_active` all'avvio e `poll_interval_changed` per vedere il valore precedente e quello applicato, in millisecondi. Un valore non valido lascia attivo l'ultimo valido e produce `poll_interval_rejected`; il recupero produce `poll_interval_recovered`. Questi log restano sul PC Windows.

## Avviare a mano la versione selezionata

Quando vuoi provare il companion e non c'è già un'istanza in esecuzione, lancia questo comando da **PowerShell sullo stesso PC Windows**:

```powershell
$launcher = Join-Path $env:LOCALAPPDATA 'OmniaStep2\omnia-step2.exe'
$config = Join-Path $env:APPDATA 'OmniaStep2\companion.json'
& $launcher -config $config -launch
```

`-launch` avvia la versione selezionata senza registrare nulla in Windows. Se il binario selezionato non supera la verifica locale, il launcher prova quello precedente, se disponibile. La dashboard mostra la versione effettivamente in esecuzione, non quella appena selezionata.

Se su un PC è già stata configurata un'attività **Omnia Step 2 Companion**, disabilitala in **Utilità di pianificazione** prima di proseguire con le prove manuali, dopo aver verificato che non ci sia un job in corso.

Use Git and code review on the development machine; the operating Windows PC only needs the versioned release ZIP, not Git or a GitHub write token. For a wider rollout, use an approved software-distribution channel or a signed release catalog with an approved channel, version compatibility and rollback. Do not auto-update by running `git pull` or remote scripts on the workstation.

Local structured debug logs are `companion.jsonl` and `companion.jsonl.1` beside the configuration, rotated at 4 MiB each. Logs include timestamps, message codes and the queue job ID; they exclude source-job IDs, bearer and lease tokens, payloads, bodies, paths and raw agent output. Raw log files are not uploaded. The companion sends only allowlisted events for each active job and normalized heartbeat reasons to the VPS dashboard. If startup fails before the log opens, run in the foreground and check the fixed error code.

## Develop and release

From v0.2.3, a missing or empty `station.token` stops startup before any network call, exits with an error and records `startup_failed` / `token_missing` in `companion.jsonl`. In v0.2.4 and later the terminal also tells you where to get the token (**Step 2 · Token postazioni Windows** in the private VPS dashboard), the exact file path in use (including `token_file` overrides), and to start the companion again after saving the file. Never paste the token into the terminal. An unreadable or malformed token also stops startup and is logged without its contents. Check the local log: a client without a valid token cannot authenticate to send an error to the dashboard.

Go standard library only. With Go 1.27.4 and Python 3 on the build host:

```sh
go test ./...
go vet ./...
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./...
mkdir -p dist
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags='-s -w -X main.version=dev' -o dist/omnia-step2.exe .
python3 scripts/package.py dev
```

The demo ZIP uses the `demo-uia` Windows job in `.github/workflows/release.yml`. It builds the pinned Vercel Labs v1.3.1 source with `windows/agent-desktop-no-autofocus.patch` (based on upstream #613), tests the native UIA client setting, and provides the helper artifact. Package only that artifact, embedding the tested helper's SHA-256 in both wrappers. This does not change the official helper pin used by the ordinary companion's optional preflight.

`go test -run TestWorker/synthetic -v` runs the explicit in-process synthetic demo against a local TLS fixture. The tests never connect to Omnia or Pratica. `windows/test-agent-setup.ps1` checks that a tampered dependency is rejected before extraction or install. The tag-only GitHub Actions workflow runs Windows contract tests, cross-builds with `CGO_ENABLED=0`, and publishes the import ZIP, its SHA256 and the demo ZIP on a `vMAJOR.MINOR.PATCH` release. Publication does not deploy anything. Before any future production enablement, validate the actual task, desktop locking and UIA behavior on an approved Windows station; a native Windows smoke test is not a Pratica demo or authorization to write.
