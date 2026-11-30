# Omnia Step 2 · Companion Windows

Lo [ZIP Windows x64 ufficiale](https://github.com/NicolaGenesin/omnia-pratiche-client/releases) contiene un solo file: `omnia-step2.exe`. Il componente Vercel UI Automation è integrato; non serve installarlo o avviarlo a parte per la prova reale. La build non è firmata: rispetta le regole aziendali per l’esecuzione di software.

## Prova reale in ambiente DEMO (v0.2.13+)

1. Su `pc-demo`, nella sessione interattiva dell’utente di Pratica, senza privilegi di amministratore, estrai lo ZIP ufficiale in una cartella locale e privata. Ferma eventuali versioni già in esecuzione. Il companion si avvia **solo a mano**: non creare attività pianificate o servizi. Se esiste già un’attività **Omnia Step 2 Companion**, disabilitala in **Utilità di pianificazione** quando nessun job è in corso.
2. Per abilitare l’ascolto della prova reale, salva questa configurazione come `%APPDATA%\OmniaStep2\companion.json`. In Blocco note usa UTF-8 e **Tutti i file**, per non aggiungere `.txt`. Conserva il token di postazione esistente come unica riga di `%APPDATA%\OmniaStep2\station.token`; non incollarlo in PowerShell, in chat o nel JSON. Se manca, recuperalo nella dashboard privata della VPS, in **Step 2 · Token postazioni Windows**. Proteggi cartella e file con permessi per il solo utente autorizzato.

   ```json
   {
     "origin": "https://omnia-pratiche.vercel.app",
     "mode": "pratica_demo",
     "poll_seconds": 2
   }
   ```

3. Apri **PowerShell nella cartella dove hai estratto il nuovo eseguibile**, quindi avvia:

   ```powershell
   .\omnia-step2.exe
   ```

4. Lascia aperta una sola bozza **Passaggio di proprietà** di Buffetti Pratica, nell’ambiente **DEMO**, con **Standby** già selezionato e **Numero di telaio** vuoto. La finestra può stare dietro al browser ma non ridotta a icona; mantieni Windows sbloccato e non cambiare bozza durante l’esecuzione. Da v0.2.15 il menu di Pratica può restare aperto se viene riconosciuto come distinto dalla bozza tramite UI Automation. Due maschere plausibili o una finestra che il client non può escludere bloccano la scrittura.
5. In dashboard, apri **Pratica** nella richiesta idonea e conferma esplicitamente **Avvia prova reale**. L’avvio di PowerShell non accoda richieste e non ci sono finestre di conferma sul PC per i singoli job. Dopo l’esito il companion resta in ascolto di nuove conferme, senza riprovare il job precedente.

La scrittura è reale: il companion può impostare **solo il VIN**, una sola volta, dopo aver verificato finestra, tipo di pratica, Standby e valore vuoto. Non abilita Standby, non cambia il focus, non usa screenshot o digitazione simulata, non allega, non salva e non invia. L’esito **verificato** richiede una nuova lettura UI Automation del valore; un esito **da verificare** o una mancata conferma dell’esito richiede un controllo in Pratica, **senza ripetere la scrittura**.

**Arresto:** usa **Stop** in dashboard. Prima dell’autorizzazione atomica del server, lo Stop impedisce una nuova scrittura; dopo l’autorizzazione una scrittura può essere già in corso e non può essere annullata. Per fermare localmente nuove azioni, crea il file `HALT` accanto a `companion.json` o premi **Ctrl+C**. Se il componente è già stato avviato per la scrittura, il client tenta comunque di rileggere il campo e comunicare l’esito, ma non scrive di nuovo.

**Log:** PowerShell mostra la versione in esecuzione, l’ID della richiesta riconosciuta, le fasi con data/ora e l’esito. La dashboard mostra le fasi ricevute. Il log locale `%APPDATA%\OmniaStep2\companion.jsonl` ruota a 4 MiB (una copia `.1`). Non ci sono VIN, token, albero UI o titoli delle finestre nei log. Un token mancante o non valido blocca l’avvio prima di ogni tentativo di connessione. Un heartbeat assente non dimostra che il PC sia spento.

## Monitoraggio e simulazione

Il comando di avvio è lo stesso. Senza `mode`, o con `"mode": "monitor"`, il companion invia solo il proprio stato e non ritira job. `"mode": "synthetic"` abilita gli eventi simulati per il solo job `kind: "synthetic"`, `payload: {"scenario":"connectivity"}` su una postazione/istanza di test autorizzata; non scrive in Pratica né usa la coda della prova reale. Una sessione bloccata o non interattiva, oppure `HALT`, impedisce il ritiro. `companion.example.json` è un esempio di solo monitoraggio.

`origin` deve essere un’origine HTTPS senza percorso, query o credenziali: il companion usa `/api/step2/client`, rifiuta i redirect e non usa i proxy dell’ambiente. `token_file` è facoltativo e accetta un percorso locale assoluto. `agent_desktop` è un’opzione preesistente per il probe in sola lettura di monitoraggio/simulazione (`version` e `permissions`) e non sostituisce il componente integrato nella modalità reale. Il timeout HTTP è di 4 s; gli errori allungano il polling fino a 60 s. Mantieni sincronizzato l’orologio del PC.

## Intervallo di polling e importazione facoltativa

Dalla stessa cartella, puoi aprire la GUI senza avviare il worker:

```powershell
.\omnia-step2.exe -gui
```

Il cursore **Intervallo di polling** va da 0,5 a 30 secondi a passi di 0,5. Salva solo `poll_seconds` nel file `poll-settings.json` accanto a `companion.json`. Il worker lo rilegge senza riavvio, senza interrompere un job o abbreviare un backoff già pianificato. Per ripristinare il valore di `companion.json`, chiudi la GUI ed elimina il file di override. Senza un intervallo impostato nella configurazione o nell’override, il valore predefinito è 10 secondi.

**Importa ZIP…** conserva le versioni ufficiali affiancate in `%APPDATA%\OmniaStep2\releases` senza richiedere il file `.sha256`. **Segna come preferita** e **Torna alla precedente** aggiornano solo la preferenza visibile nella GUI. Non avviano né sostituiscono il worker. Il comando senza flag avvia sempre **l’eseguibile della cartella da cui lo richiami**, indipendentemente da quella preferenza. Per aggiornare, a companion fermo estrai lo ZIP della nuova release e lancia il medesimo comando dalla nuova cartella. Non usare Git o script remoti dalla postazione.

### Diagnostica Pratica in sola lettura (v0.2.16+)

Se una prova si ferma a `snapshot_failed`, non riavviarla alla cieca. Ferma il worker, lascia aperta la bozza DEMO, esegui `.\omnia-step2.exe -gui` dalla cartella estratta e premi **Verifica Pratica (sola lettura)**. La verifica locale legge la struttura UIA delle finestre Pratica senza focalizzarle, non chiede il valore del VIN e non accoda né scrive nulla. Nel terminale stampa una sola riga `pratica_probe` con conteggio e codici per finestra, senza dati o titoli. Condividi solo quella riga.

Da v0.2.17, per `identity_unproven` o un albero incompleto, `/completa=` riporta l'esito di una seconda lettura della stessa finestra con il budget completo. Se neppure questa conferma l'identità, il worker continua a bloccare la scrittura. Non trattare la diagnostica come conferma di un VIN vuoto o di una compilazione riuscita.

### Diagnostica live assistita (solo DEMO)

1. Su `pc-demo`, attendi la fine di eventuali prove e ferma il worker in PowerShell con **Ctrl+C**. Chiudi qualsiasi altra diagnostica. Usa `companion.json` in modalità `pratica_demo`, con l’origine HTTPS privata autorizzata della VPS abilitata per la diagnostica e il token di postazione esistente. Non copiare il token in chat, nel terminale o nel JSON. Se manca o non è valido, verifica il token nella dashboard privata.
2. Apri Pratica nell’ambiente **DEMO con soli dati fittizi**; lascia la finestra aperta, non ridotta a icona, e Windows sbloccato. L’osservatore deve avere già aperto la diagnostica nella dashboard privata. Esegui `.\omnia-step2.exe -gui`, premi **Avvia diagnostica live (DEMO)** e conferma solo se queste condizioni sono rispettate. Aprire la GUI da sola non invia nulla. **Verifica Pratica (sola lettura)** resta il pulsante separato e locale, senza connessione alla dashboard.
3. Premi **Stop diagnostica live** (oppure chiudi la GUI) per fermare l’osservazione e chiedere la cancellazione dei dati della sessione sulla VPS. La sessione dura al massimo **5 minuti**; il blocco di Windows, `HALT` o una comunicazione non confermata la interrompono, senza ripartenza automatica. Se la rimozione non è confermata, avvisa l’osservatore e attendi la scadenza invece di riprovare alla cieca.

Il PC avvia solo richieste HTTPS in uscita. Invia lo stato ogni **5 secondi** e la struttura numerica delle sole finestre Pratica riconosciute solo quando cambia. Non invia testo, valori, titoli, riferimenti, identificativi di finestre/processi o screenshot e non salva l’albero sulla postazione. Non modifica Pratica e non accoda job. Un albero incompleto o in attesa di conferma non prova la disponibilità di Pratica né autorizza una scrittura.

## Sviluppo e rilascio

Solo Go standard library. Con Go 1.27.4 e Python 3:

```sh
go test -race ./...
go vet ./...
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./...
mkdir -p dist
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags='-s -w -X main.version=dev' -o dist/omnia-step2.exe .
python3 scripts/package.py dev
```

I test Go usano HTTPS locale con un desktop UIA simulato; non contattano Omnia né toccano Pratica. La build `dev` senza il componente integrato non può scrivere in Pratica. In release, il job Windows compila la revisione fissata di Vercel Labs `agent-desktop` v1.3.1 con la patch `windows/agent-desktop-no-autofocus.patch`, verifica il comportamento senza auto-focus e prova l’avvio dell’eseguibile **senza argomenti e senza token** su Windows. La release usa `-tags embedded_uia` e verifica il digest del componente integrato. La licenza Apache, le attribuzioni e la nota di modifica sono nel file pubblico `agent-desktop-attribution.txt` accanto allo ZIP; lo ZIP contiene solo `omnia-step2.exe`.
