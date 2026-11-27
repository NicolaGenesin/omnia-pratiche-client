# Omnia Step 2 Windows companion

A Windows x64 executable for outbound HTTPS station monitoring and an explicitly enabled **synthetic connectivity check**. The release ZIP contains one executable. No Go, Python, Node, Windows SSH, inbound port, service, or screenshot tool is required on the station. No Pratica/Buffetti actions, draft creation, submission, or Standby automation exist in this build.

## Install and configure

Use a signed-in, non-elevated Windows x64 desktop user on a supported Windows 10/11 version. Use a private, local directory owned by that user; do not allow other users to modify the executable, helper directory, configuration, or token. Download and verify the ZIP against its released `.zip.sha256` (`Get-FileHash -Algorithm SHA256 <zip>`), then extract `omnia-step2.exe` to a stable path such as `%LOCALAPPDATA%\OmniaStep2\omnia-step2.exe`. The development build isn't signed; follow the organization's code-signing and application-control rules rather than bypassing them.

Create `%APPDATA%\OmniaStep2\companion.json` from `companion.example.json`. Set `origin` to the approved **HTTPS origin only**, e.g. `https://staging-omnia.example.org`, without a path, query, or credentials. The executable always posts to `/api/step2/client`. It rejects redirects (including same-host redirects) and uses normal Windows trust for TLS without environment proxies. Use an appropriate test station and scoped token, not a production credential for the demo.

Store the station bearer as the only line of `%APPDATA%\OmniaStep2\station.token` (ASCII/UTF-8); it is `om2_` followed by exactly 43 base64url characters. The token is loaded only at process start and never passed on a command line, passed to the helper, or logged. Apply restrictive Windows ACLs to both the state directory and token. Set `token_file` only if using a different absolute local path. Other keys are `mode` (`monitor` by default), `poll_seconds` (2–30, default 10), and optional `agent_desktop` (absolute path to the pinned executable).

```powershell
$exe = Join-Path $env:LOCALAPPDATA 'OmniaStep2\omnia-step2.exe'
$config = Join-Path $env:APPDATA 'OmniaStep2\companion.json'
& $exe -version
& $exe -config $config -check  # checks locally; no VPS connection
& $exe -config $config         # foreground; Ctrl+C stops
```

### Optional read-only UIA preflight

The companion is standalone for monitoring and synthetic work without UIA. It does **not** bundle agent-desktop. For the optional Windows UIA permission probe, use only the official Vercel Labs native x64 CLI `agent-desktop` **v1.3.1**. Run the repo's `windows/install-agent-desktop.ps1` from the intended user's PowerShell (optionally pass `-ArchivePath` for offline installation). That script verifies the pinned release archive and executable SHA256 before installation. Add the printed absolute path to `agent_desktop` in JSON (escape backslashes). The companion also verifies the executable SHA256, then can call only `version` and `permissions` without flags. No task data is supplied or read by those calls. A probe failure reports `agent_unavailable`; success shows only the helper and accessibility preflight responded, not that Pratica is ready. Do not weaken endpoint protection or Windows policy if the unsigned helper is blocked. Update the helper only with a coordinated companion revision that repins it.

### Synthetic connectivity demo

Set `"mode": "synthetic"` explicitly with an authorized test endpoint and test station. Leave `agent_desktop` unset to test connectivity alone. Use a signed-in, unlocked Windows desktop, and issue one synthetic job on the test endpoint with `kind: "synthetic"` and `payload: {"scenario":"connectivity"}`. A successful run emits `started`, `preflight_ok`, `simulated`, `finished`, and then completes with `outcome: simulated`, `code: simulated`. The job does not touch any app or file associated with Pratica. `monitor` never claims a job; even if the helper works, it reports `pratica_unavailable` because Pratica has not been verified. A locked, disconnected or noninteractive session never claims, including in synthetic mode.

Create a `HALT` file beside the configuration to stop claims and prevent new actions on a held lease; it still sends an unavailable heartbeat (reason `configuration`). A call already sent cannot be recalled. This local switch does not modify, disable or supersede server-side or host safety guards. For a full stop, stop the task or process. A missing heartbeat is not proof the PC is off.

Lease handling is serial. The companion renews before the short synthetic sequence, bounds each request by both its timeout and the lease deadline with a two-second margin, and stops on a stale response (409). After a failure on a known, non-stale lease it waits for expiry before another claim; it never retries an ambiguous job update. The station relies on the server to atomically gate claims and handle expiry/recovery if a claim response was lost. HTTP requests time out in four seconds; the poll backs off up to 60 seconds after failures. Keep station time synchronized.

### Start at logon, update, or remove

#### Recommended: choose a local release in the GUI (v0.2.0+)

1. Put the v0.2.0+ executable at a stable path, e.g. `%LOCALAPPDATA%\OmniaStep2\omnia-step2-launcher.exe`. This is the same executable from the ZIP, renamed for clarity. Keep the configuration path and token as before.
2. Download the desired releases **and their matching `.zip.sha256` files** from the private GitHub Releases page with your own authorized browser. Keep each pair in the same local directory. The checksum protects against corruption, not a substituted ZIP and checksum pair; only import both from the official trusted source. This version has no signed remote catalog, downloader or unattended updater.
3. Open the native GUI with `$launcher = Join-Path $env:LOCALAPPDATA 'OmniaStep2\omnia-step2-launcher.exe'` and `& $launcher -config $config -gui`. You can create a desktop shortcut with those same arguments so the picker opens when launched from the shortcut. Use **Importa ZIP…**, select a release, then **Usa al prossimo avvio**. **Torna alla precedente** selects the previously chosen release. The GUI does not stop or restart the worker, so selection is safe while a lease is active. No GUI opens at Windows logon.
4. In the intended Windows user session, during an idle maintenance window, run:

   ```powershell
   .\windows\install-logon-task.ps1 -Executable $launcher -Config $config -ManagedReleases
   ```

Managed logon starts the selected local binary. If it fails integrity checks, the launcher attempts the previous verified binary instead; it does not retry another version after launching a worker. The dashboard's heartbeat still reports the actual running worker version. Imports are side by side under a `releases` directory next to the configuration, never over existing versions. Keep the directory private to the intended user and avoid network/roaming paths. CLI equivalents for unattended setup **by the operator** are `-import-release`, `-list-releases`, `-select-release`, `-rollback-release` and `-launch`; they do not access GitHub. Only select versions compatible with your server's API.

#### Direct executable (legacy)

From the **same Windows local desktop user**, run the repository script:

```powershell
.\windows\install-logon-task.ps1 -Executable $exe -Config $config
Get-ScheduledTask -TaskName 'Omnia Step 2 Companion'
# Optional first start after explicitly authorizing this station and endpoint:
Start-ScheduledTask -TaskName 'Omnia Step 2 Companion'
```

The task runs at that user's future interactive logons with least privileges and no stored password. It does not run before sign-in; do not replace it with a Windows service or a SYSTEM/Session 0 task for UIA. To update or rotate the bearer, stop the task, wait until the companion exits, verify the new ZIP and replace the executable at the same path (retain the last verified build for rollback), then start the task. Config, token and logs remain separate. Rollback uses the previous verified executable. To remove the task, stop it and use `Unregister-ScheduledTask -TaskName 'Omnia Step 2 Companion' -Confirm`; then remove program/state files according to local retention policy.

Use Git and code review on the development machine; the operating Windows PC only needs the versioned release ZIP, not Git or a GitHub write token. For a wider rollout, use an approved software-distribution channel or a signed release catalog with an approved channel, version compatibility and rollback. Do not auto-update by running `git pull` or remote scripts on the workstation.

Local structured debug logs are `companion.jsonl` and `companion.jsonl.1` beside the configuration, rotated at 4 MiB each. Logs include timestamps, message codes and the queue job ID; they exclude source-job IDs, bearer and lease tokens, payloads, bodies, paths and raw agent output. Raw log files are not uploaded. The companion sends only allowlisted events for each active job and normalized heartbeat reasons to the VPS dashboard. If startup fails before the log opens, run in the foreground and check the fixed error code.

## Develop and release

Go standard library only. With Go 1.27.4 and Python 3 on the build host:

```sh
go test ./...
go vet ./...
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./...
mkdir -p dist
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags='-s -w -X main.version=dev' -o dist/omnia-step2.exe .
python3 scripts/package.py dev
```

`go test -run TestWorker/synthetic -v` runs the explicit in-process synthetic demo against a local TLS fixture. The tests never connect to Omnia or Pratica. `windows/test-agent-setup.ps1` checks that a tampered dependency is rejected before extraction or install. The tag-only GitHub Actions workflow runs Windows contract tests, cross-builds with `CGO_ENABLED=0`, verifies the one-file ZIP and publishes ZIP + SHA256 on a `vMAJOR.MINOR.PATCH` release. Publication does not deploy anything. Before any future production enablement, validate the actual task, desktop locking and UIA behavior on an approved Windows station; a native Windows smoke test is not a Pratica demo or authorization to write.
