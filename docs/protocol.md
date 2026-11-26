# Protocol reference

Candidate rows use exactly `KIND<TAB>ESCAPED_DISPLAY<TAB>PADDED_BASE64_PAYLOAD`, framed by NUL for fzf input. The closed kind set is local, directory, file, zoxide, drive, and `KindVirtual`. Payloads are nonempty canonical payload base64: decoding then re-encoding must produce the identical padded text. The only virtual payload is the target `drives`, whose canonical payload is `ZHJpdmVz`; it is navigation metadata, not a filesystem path.

The zoxide source boundary accepts at most 4 MiB total output, 1,000,000 rows, and 128 KiB per row. These limits match the protocol's external output and candidate-count bounds while covering legal platform paths, including Windows extended paths. An exact limit is valid; limit plus one is a malformed soft failure, all records are discarded, and the child is cancelled and reaped.

Callbacks have a closed grammar: events are exactly `e:mi`, `e:ma`, `e:es`, `e:fw`, `e:up`, `e:sl`, `e:hm`, `e:en`, `e:rs`, `e:mk`, `e:sf`, `e:fa`, `e:qy`, or `e:il`; `e:sf` toggles the candidate source between the browser and the platform's indexed source, `e:fa` forces files-only indexed search, and `e:qy` updates editable-path completion. Mark callbacks use `FZF_CURRENT_ITEM` and update the authoritative per-source cache before fzf's native toggle action. Source switching does not transport or infer marks from fzf's selected-file placeholder. Preview is exactly `p` or the fixed local `p:invalid`; display is exactly `d`; info is exactly `i:cd` or `i:cp`; coordinator-backed loads are `l:<positive decimal generation>:<positive decimal eventID>`, while non-coordinator loads may use `l:<positive decimal generation>`; streamed source switches load `l:s:<positive decimal stream ID>`; no component permits zero, sign, or leading zero. The fixed local `l:empty` is a zero-byte candidate source, and `p:invalid` writes exactly `[Invalid Path]`. Fixed local callbacks accept no query or path arguments and bypass IPC. The local `v:<unpadded URL-safe base64>` callback decodes at most 32 KiB of literal text for fzf query, search, and prompt transforms; decoded text is written as data, never interpreted as shell or action syntax. `FZF_CURRENT_ITEM` carries the selected wire row. The callback parser rejects every other form instead of interpreting shell text.

Candidate source is independent of interaction mode. Browser is the zero
value for compatibility; indexed identifies entries read from the platform's
index. Linux's default indexed source is the live Unearth index, queried in
strict live-index mode with hidden entries enabled; an unavailable index does
not trigger a filesystem walk or FSearch fallback. Non-Linux retains the saved
FSearch 6.0 snapshot and selects `$XDG_DATA_HOME/fsearch/fsearch.db` when
XDG_DATA_HOME is absolute, otherwise `$HOME/.local/share/fsearch/fsearch.db`.
Indexed records retain authoritative path bytes; escaped full paths are labels
only. Search matching uses fzf semantics.

On initial Linux `search`, stdin records are provisional until the strict CLI
exits successfully and the picker installs the authoritative generation. Then
fzf reads EOF and calls the one-time `e:il` load event. The picker rejects
selection before both steps complete. Deploy the picker with a compatible
Unearth client that supports `--stream-index-binary`.

On Linux, both Ctrl+F and Ctrl+Shift+F stream when switching from the browser
to the indexed source in sessions without the CD zoxide enrichment coordinator.
Ctrl+Shift+F filters out directories as records arrive. The `e:sf` or `e:fa`
effect publishes the indexed state without building candidates, unbinds the
list-dependent keys except Ctrl-F, and starts an asynchronous `reload(l:s:<id>)`.
Typing and cursor movement stay live while records arrive; every other event is
ignored and previews resolve nothing. The stream callback publishes the complete
generation before its response ends, after which fzf's load event reports `e:il`
and the picker restores the indexed header and saved marks. Ctrl-F while
loading cancels the stream and restores the saved browser view; a failed stream
restores it with the retry header. Esc still aborts. Because fzf collects the
actions of events queued together before running them, the `load` event only
triggers `ctrl-alt-shift-end`, whose `e:il` binding is unbound except while a
load is awaited. CD sessions with the coordinator and other platforms keep
synchronous generation loads.

The `e:fa` event forces files-only indexed search, including from a CD
session. It is bound to `ctrl-alt-f` (the terminal mapping for Ctrl+Shift+F).
The underlying browser context stays intact. `selection_limit` effects set
fzf's native limit to 1 for ordinary CD or 4096 for files-only search.
Forced acceptance uses the `insert` output key and is validated against the
authoritative indexed snapshot. CD/CP commands then emit absolute paths in the
requested format and exit with status **10**, telling the Zsh adapter to insert
without executing. Ordinary acceptance and standalone search still exit 0.
Adapters that do not support this outcome must treat exit 10 as a non-success.

Event JSON is `opcode`, `key`, `query_base64`, `current_item_base64`, and optionally `selected_records_gzip_base64`, which contains bounded gzip-compressed NUL-framed authoritative wire rows. An event response is `{"effect":{...},"event_id":N}`. Coordinator-backed CD events carry an opaque nonzero `event_id`; CP and other no-coordinator backends use `event_id: 0` and require no finalization. The authenticated POST /v1/event/finalize route accepts exactly `{"event_id":N,"applied":true|false}` for a nonzero ID. `applied` is true only after the callback has rendered the complete action and written all action bytes; false is a hard callback-application failure that closes input, cancels source/work, and is returned by the picker. The protocol retains the idempotent event finalization rule for duplicate event acknowledgements. Load JSON is `generation` plus `event_id`; coordinator loads must use the exact event ID encoded in the load command. The authenticated POST /v1/load/finalize route accepts exactly `{"event_id":N,"applied":true|false}`. Load finalization is true only after all returned candidate bytes have been written; false is the same hard failure. Unknown, stale, replayed, or mismatched load IDs/generations are rejected and release nothing; the display request is `{}` and its response is `{"header":"..."}`; preview JSON is `phase`, `current_item_base64`, and, only where the phase permits it, `renderer`, `duration_us`, `child_starts`, `max_live_children`, and `outcome`. Preview phases are `resolve`, `started`, and `finished`; native finished telemetry has zero child starts/live children. The callback environment accepts only the controlled loopback address and token credentials (`SHELL_PICKER_ADDR` and `SHELL_PICKER_TOKEN`); credentials are strict canonical encodings, not shell arguments. The callback application failure is the hard terminal error for an exact unapplied event or load finalization; callback application failed means the coordinator has terminalized.

`e:rs` is the one-shot transient-view restore event. An invalid list/preview first reloads `l:empty`; `wait` defers selecting `p:invalid` and arming `change` until the reload completes. The next edit sends `e:rs`; this launch-view-only restore reloads the exact prior generation with its event-qualified load and resets the normal preview and transient binding. Entering the invalid view deactivates, cancels, and discards active initial enrichment. Its initial input closes after the invalid action is delivered, allowing fzf to start the empty reload. Navigation and restore actions also close initial input at applied event finalization; their exact load reservations remain held until applied load finalization. Ordinary mode transitions may carry a same-generation restore generation, but suppress that reload while initial enrichment is active and keep it streaming.

## Loopback IPC

```trace-schema
event,outcomes,generation,renderer,counters,optional_fields
@numeric_bounds,candidate_count=0..1000000|child_starts=0..3|duration_us=0..86400000000|generation=0..18446744073709551615|max_live_children=0..1<=child_starts|schema=2|sidecar_attempt=0..1000000|timestamp=required-rfc3339nano-utc|timestamp_input=zero-or-now-24h0m0s..now+1s|zoxide_attempts=0..1000000|zoxide_exits=zoxide_starts|zoxide_live=0|zoxide_max_live=0..zoxide_starts|zoxide_processes=zoxide_starts|zoxide_starts=0..zoxide_attempts,,,,
@renderers,bat|bat-fallback|chafa|chafa-fallback|exiftool|exiftool-fallback|eza|eza-fallback|ffmpeg|ffmpeg-fallback|ffmpegthumbnailer|ffmpegthumbnailer-fallback|file|file-fallback|glow|glow-fallback|gzip|gzip-fallback|kitten|kitten-fallback|native|pdftoppm|pdftoppm-fallback|tar|tar-fallback|unzip|unzip-fallback|xz|xz-fallback,,,,
@zoxide_outcomes,cached|cancelled|malformed|missing|not-run|ok|pending|process-error|timeout,,,,
@zoxide_policies,cached|fresh,,,,
session.start,cd|cp|search,0,none,0/0,
generation.start,ok,0|nonzero,none,0/0,
generation.publish,ok,0|nonzero,none,0/0,actor_queue_wait_us|candidate_count|local_us|path|transform_us|zoxide_*:policy+outcome|zoxide_us
generation.discard,cancelled|error|stale|superseded,0|nonzero,none,0/0,actor_queue_wait_us|local_us|transform_us|zoxide_*:policy+outcome|zoxide_us
fzf.start,ok,0,none,0/0,
fzf.exit,aborted|error|ok,0,none,0/0,
callback.display,error|ok,0,none,0/0,callback_ipc_us
callback.display.start,started,0,none,0/0,
callback.event,en|error|es|fa|fw|hm|il|ma|mi|mk|qy|rs|sf|sl|up,0,none,0/0,callback_ipc_us
callback.event.start,started,0,none,0/0,
callback.info,error|ok,0,none,0/0,
callback.info.start,started,0,none,0/0,
callback.load,error|ok,0|nonzero,none,0/0,load_us
callback.load.start,started,0|nonzero,none,0/0,
callback.preview,error|ok,0,none,0/0,
callback.preview.start,started,0,none,0/0,
preview.dispatch,error|ok,0,required:@renderers,0/0,
preview.finished,error|ok,0,required:@renderers,native=0/0;non-native=0/0|1/0|1/1|2/0|2/1|3/0|3/1,
preview.cancel,cancelled,0,required:@renderers,0/0,
preview.exit,error|ok,0,required:@renderers,native=0/0;non-native=0/0|1/0|1/1|2/0|2/1|3/0|3/1,
session.close,aborted|accepted|error,0,none,0/0,
sidecar.get,success|terminal|transient,0,none,0/0,local_us|sidecar_attempt
sidecar.post,success|terminal|transient,0,none,0/0,local_us|sidecar_attempt
sidecar.stop,context-canceled|readiness-timeout|requested|terminal|transient-window,0,none,0/0,local_us
zoxide.enrichment,discarded|failed,nonzero,none,0/0,zoxide_*:policy+outcome|zoxide_us
zoxide.enrichment,published,nonzero,none,0/0,candidate_count|zoxide_*:policy+outcome|zoxide_us
```

The listener binds `127.0.0.1:0`. Routes use the literal `RequestURI` /v1/event, /v1/event/finalize, /v1/load, /v1/load/finalize, /v1/load/stream, /v1/display, or /v1/preview; `RawQuery` and `RawPath` must both be empty. Before constant-time token comparison, the server requires exactly one Authorization field with exactly one value in the grammar `Authorization: Bearer <token>`.

/v1/load/stream accepts exactly `{"stream":N}` for a nonzero ID and uses the same authentication and validation. Only the active streamed switch is accepted, by exactly one request; unknown, retired, or replayed IDs are rejected with 404 before any record is written. The `application/octet-stream` body is flushed as records are decoded and shares the 256 MiB framed-candidate limit. A failure before the first byte returns an error status; a later failure aborts the connection, so the callback never reports a partial list as complete. The client allows two minutes per stream.

The local `info` callback records its privacy-safe start and completion directly through the inherited trace sink; it carries no query, current-item, path, credential, generation, or error-text fields and does not use a session IPC invocation route.

/v1/event/finalize and /v1/load/finalize use the same loopback bearer authentication, method, content-type, body-size, and strict-object validation as the other routes. Event and load IDs are the only authority: the server never accepts a client-supplied effect, generation correlation, or release instruction. An active-stream mode change suppresses its same-generation restore reload while preserving mode/search/prompt/rebind/query effects. Invalid-view entry and navigation deactivate/discard enrichment before reload; `e:rs` preserves its exact restore load. Event callbacks serialize until exact action/load finalization. Applied event finalization acknowledges delivered action bytes and closes the original input for navigation, restore, or the invalid empty reload. Reload/restore reservations remain held until the matching /v1/load has cloned and framed the exact bytes and applied load finalization releases them. Ordinary mode transitions leave the source active; accept/abort finalization never closes input; fzf process exit or explicit picker cleanup owns that close.

Only POST with `Content-Type: application/json` is admitted. Event requests are limited to 16 MiB; other JSON requests and ordinary JSON responses are limited to 64 KiB. Event responses are limited to 512 KiB to allow bounded per-source selection restoration. Load `application/octet-stream` responses and indexed preflight use the same 256 MiB framed-candidate limit; the separate selected-file callback input remains limited to 64 MiB. Telemetry-empty client responses are limited to 1 KiB. Decoding and draining use limit plus one bytes to distinguish overlimit input; every body is closed, and an overlimit response is not eligible for connection reuse. The server also disables keep-alives and bounds concurrent handlers.

Trace is newline-delimited JSON schema 2. The runtime emits and accepts schema 2 only; legacy schema 1 records are rejected rather than silently reinterpreted. Every record has `schema`, `time`, `session`, `event`, `generation`, `candidate_count`, `renderer`, `child_starts`, `max_live_children`, and `outcome`; optional fields are `path`, `zoxide_policy`, `zoxide_attempts`, `zoxide_starts`, `zoxide_exits`, `zoxide_processes`, `zoxide_live`, `zoxide_max_live`, `actor_queue_wait_us`, `callback_ipc_us`, `local_us`, `zoxide_us`, `zoxide_outcome`, `sidecar_attempt`, `transform_us`, and `load_us`. Events include `callback.info.start`, `callback.event.start`, `callback.display.start`, `callback.preview.start`, and `callback.load.start` with `outcome=started`, followed by base callback completion events with privacy-safe success or `error` outcomes. Other events are `session.start`, `generation.start`, `generation.publish`, `generation.discard`, `zoxide.enrichment`, `fzf.start`, `fzf.exit`, `callback.info`, `callback.event`, `callback.display`, `callback.preview`, `callback.load`, `preview.dispatch`, `preview.finished`, `preview.cancel`, `preview.exit`, `session.close`, `sidecar.get`, `sidecar.post`, and `sidecar.stop`. Sidecar diagnostics contain only operation category, bounded attempt counter, duration, and closed stop reason; they never contain URLs, bodies, credentials, or picker state. The default callback path may emit callback starts and completions; the enabled static-header sidecar path deliberately emits no `callback.info` or `callback.display`, while preview callback records remain invocation traces. Session and path values are truncated SHA-256 redactions; paths, credentials, and error text are not emitted. Trace is diagnostic observation, not a performance guarantee, authorization record, or unredacted audit log.

The machine table is the validator contract. `@renderers`, `@zoxide_policies`, and `@zoxide_outcomes` are the exact accepted vocabularies. Every preview event requires a renderer, while every non-preview event requires an empty renderer. A generation is an unsigned 64-bit value and may be nonzero only for generation start/publish/discard, `zoxide.enrichment`, and callback load start/completion; `zoxide.enrichment` always requires a nonzero generation. Candidate count is 0..1,000,000 and may be nonzero only for generation publish and a `published` zoxide enrichment; path applies only to generation publish. Every recorded `time` is required RFC3339Nano UTC. A caller may omit the input timestamp to use the current time, or supply one inclusively bounded from 24 hours before validation through one second after it.

All six input durations are bounded from zero through 24 hours inclusive and are emitted as microseconds from 0 through 86,400,000,000. Generation timings apply only to publish/discard, callback IPC applies to callback event and callback display, load timing only to callback load, and sidecar local timing applies only to sidecar diagnostics. Sidecar operation records require an attempt from 1 through 1,000,000; sidecar stop records never carry an attempt. The `zoxide_*` bundle means policy plus outcome and may include zoxide counters/duration; it occurs only on generation publish/discard or `zoxide.enrichment`. Zoxide counters are nonnegative; attempts are at most 1,000,000 and bound starts; exits and processes equal starts; live is zero; and `zoxide_max_live` is 0..starts. The runtime coordinator guarantees at most one zoxide source process for a picker session, with balanced starts/processes counts within the attempts bound. `pending` is reserved for the initial CD local generation publication and must have zero terminal counters and duration; schema 2 never permits `pending` on `zoxide.enrichment`. A zoxide enrichment requires a terminal source outcome (never `pending` or `not-run`), exactly one lifecycle outcome of `published`, `discarded`, or `failed`, and never carries a path. Child counters are always zero except on preview.finished and preview.exit; there child starts are 0..3, max live is 0..1 and never exceeds starts, and native remains 0/0.

The initial CD local `generation.publish` is the normal terminal for its existing `generation.start`, but it is only a local snapshot and carries zoxide policy plus `pending`. The one asynchronous source later emits the standalone `zoxide.enrichment` terminal: `published` names the `Actor.Enrich` generation and total merged snapshot, while `discarded` and `failed` always name the immutable initial generation captured by `Activate`, with zero candidates. Navigation and stale/current-base changes remain coordinator mechanics and never change the nonpublished trace identity. The enrichment event is not a generation start/publish pair. CP emits no zoxide enrichment event; its candidates come from local browsing or the platform's indexed source.
