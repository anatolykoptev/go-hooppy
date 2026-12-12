# Changelog

## Unreleased


### Deprecated

* **`CopySearchPost` library function + `search copy` CLI command + `hooppy_copy_search_post` MCP tool**: the copy family is collapsed onto a single corrected path. The historical `CopySearchPost` (PUT /posts/copy) created empty posts — it used a different wire shape (singular `search_post_id` int) from Rewrite/Import (comma-joined `ids` string), did not support batch, and its endpoint silently ignored the `search_post_ids` slice. The exported symbol is KEPT as a deprecated shim so existing consumers compile, but it now delegates to `ResolveSearchPost` + `PublishPost` (the same corrected path `ImportSearchPost` uses), preserving text + attachments (photos, videos, links) from the resolve step. NOTE: the shim ignores `payload.Texts` and `payload.Attachments` (the resolve step fills both) — a consumer passing `Texts` now gets the resolved original text, not the override; use `RewriteSearchPost` to override text. The CLI `search copy` subcommand is kept as a deprecated alias for `search import` (prints a one-line deprecation note to stderr); the MCP `hooppy_copy_search_post` tool is kept with a deprecation note in its description. Migration: use `search rewrite --post-id` (override text) or `search import --post-id` (keep original text) — both resolve via `ResolveSearchPost` (GET /posts-search/{id}/edit?as_copy=1) and publish via `PublishPost` (POST /posts with as_copy=1). The `copySearchPostIDs`, `buildCopyPayload`, and `downloadPhoto` helpers are removed (replaced by the resolve step's attachment mapping; `buildCopyPayload` is restored as the deprecated `search copy` flag validator). The `ScrapedPhotoAttachment`, `SearchPostPhotos`, and `SearchPostNonPhotoAttachments` attachment helpers are KEPT as `// Deprecated:` shims delegating to `SearchPostEditAttachments` so existing consumers compile — they are no longer the maintained path (use `ResolveSearchPost`, which returns `SourceContent.Attachments` already in the write shape).

### Changed

* **`posts delete` / `posts move` / `posts edit` and their MCP tools now run on the shared `ops` layer (#164, #165, #167, #172).**
  * One op each (`ops.DeletePosts`, `ops.MovePosts`, `ops.GetPostEdit`) serves the single and the batch form on both surfaces; `hooppy_delete_post` and `hooppy_move_post` stay as single-id adapters of the same ops.
  * `posts delete` accepts `--ids 1,2,3` as well as the positional id (#164). The two are mutually exclusive.
  * New MCP tool `hooppy_get_post_edit` returns the same JSON as `posts edit` (#167).
* **BEHAVIOUR CHANGE — delete refuses bad id lists before any request (#165).**
  * An empty list, an id <= 0 or a repeated id is refused: exit 1 on the CLI, a tool error on MCP, zero HTTP requests. On main an id 0 reached the server, which can fabricate a success entry for it or fail the whole call.
  * `hooppy_batch_delete_posts` `ids` now also accepts a comma string (`"5,6"`), like the other id lists.
* **BEHAVIOUR CHANGE — delete reports every id and has a partial exit code.**
  * The result is `{success, deleted:[…], failed:[{id,error}], note}`; `success` is kept, so `{"success": true}` readers still work.
  * When the server refuses the whole batch request (an HTTP error other than 401/403/429, or `success:false`), the ids are now deleted one by one so the result says which ones went. The batch endpoint itself carries no per-id answer.
  * A 404 on the batch request itself is terminal: the base URL, route or account is wrong, so it is an error (exit 1) after that one request, with no per-id run. A half-applied batch shows as a 5xx or `success:false`.
  * In the one-by-one run that follows a refused batch a 404 means the id is already gone (a half-applied batch removed it): it is listed under `already_gone` and counts as success (exit 0 when nothing else failed), but only when at least one id of the run was really deleted. If every id answered 404 and none was deleted, the run is an error (exit 1, a tool error on MCP) that keeps the per-id record and a `note` naming a possible wrong base URL or account. `deleted`, `already_gone` and `failed` partition the input. A 404 on the single-id form (`posts delete <id>`, or `--ids` with one id) is NOT read that way, since no batch came before it: it stays a failure.
  * A 401, 403, 429, a missing answer or a cancelled context stops the per-id run and marks the rest `not attempted`; so do three 5xx answers in a row. A 5xx followed by a success does not count.
  * Exit codes: 0 every id deleted (or already gone beside at least one deleted), 1 error or nothing deleted, 2 partial (the full record is on stdout). On MCP a partial outcome is `{status:"partial", result, partial_error}`, not a tool error.
* **BEHAVIOUR CHANGE — a failed single-id delete now prints a JSON record to stdout.**
  * `posts delete <id>` that fails used to print nothing on stdout, only the error on stderr, exit 1. It now prints `{success:false, deleted:[], failed:[{id,error}]}` to stdout as well, the same record the batch form prints. Scripts that treated an empty stdout as "failed" must read the exit code or the record.
* **BEHAVIOUR CHANGE — batch move is guarded like the single move (#172).**
  * `posts move --ids …` with more than one id and `hooppy_batch_move_posts` used to move non-schedule posts without a check. The server's move turns any post into a schedule-driven one, so a publish-now post would be published again and a fixed-date post would lose its own pages and date.
  * Every id is now read first (`GET /posts/{id}/edit`). A batch of N ids therefore costs 2N GET requests (this check before the move, a publication_date read after it) plus one POST. If any post is not `publication_when_type=3`, carries another id, or cannot be read, the WHOLE batch is refused before the move and the error names each such post.
  * The reads stop early: the first 401, 403, 429, missing answer or cancelled context, or three 5xx in a row, ends the guard and refuses the batch with that one error, which says how many ids were not checked (the cause stays reachable with `errors.As`). The post-move date reads follow the same rule; the move has already happened, so the ids left unread get a `slot_lookup_error` saying `not attempted` instead of an error. The rule is one shared type, `hooppy.BulkStop`, also used by the delete fallback.
  * The guard lives in `BatchMovePosts`, so library callers get it too; `MovePost` is now a batch of one. The guard checks when_type only: a `when_type=3` post that already published is still re-armed by the move.
* **`posts move` output and arguments.** The positional form keeps the flat `{success, schedule_id, publication_date}`; `--ids` keeps `{success, moved:[…]}`, now for one id as well (as before). Warnings on stderr use the batch wording for both. `--ids` is now an integer-list flag: `--ids ""`, a non-integer and a space after a comma (`1, 2`) are flag errors (the old parser trimmed spaces). The target schedule must be positive.
* **Library: `DeletePost` and `BatchDeletePosts` refuse an id <= 0 before any request, and `BatchMovePosts` runs the when_type guard (2N reads for N ids; see above).** New exported `IsServerAnswer`, `BulkStop` and `MaxConsecutiveServerErrors` carry the stop rule. `MovePost` is `BatchMovePosts` with one id.
* **One shared builder for `search copy` / `search rewrite` / `search import` (#139, #140, #141, audit F-7).**
  * Three `ops` functions now own validation and request building for both the CLI and the MCP tools, replacing six hand-kept builders.
  * Contradictory combinations are refused before any request, with exit 1 on the CLI and a tool error on MCP:
    * pages under when-type 3 (#139);
    * a non-empty `--date/--hours/--minutes` under when-type 1 or 3 (#140).
  * Batch publishing always sends one id per request, so the server's HTTP 500 on comma-joined ids (#141) cannot occur.
* **New: `search import` gains `--to`, `--date`, `--hours` and `--minutes`** (F-7), so the CLI can publish to chosen pages and at a fixed date, as the MCP tool already could.
* **BEHAVIOUR CHANGE — MCP: an omitted `publication_when_type` now means 3 (queue by schedule).**
  * It was previously refused.
  * With `schedules_ids` the post is queued. With `selected_pages_ids` and no when-type the call is refused, and it never publishes now.
  * The CLI default was already 3 and is unchanged.
* **BEHAVIOUR CHANGE — `publication_how_type` follows the target.**
  * Under when-type 1/2 it defaults to 1, "selected pages", per `openapi.yaml` `POST /posts`.
  * An explicit how-type 2 (page set) under when-type 1/2 is refused before any request, because these tools carry no `project_id`. On main it was sent without one, which the spec calls invalid.
  * Under when-type 3 each command keeps its previous default: copy/rewrite 1, import 2.
  * On MCP an omitted how-type was previously sent as 0.
* **MCP id lists accept both forms.** `search_post_ids`, `selected_pages_ids` and `schedules_ids` accept a JSON integer array or a comma-separated string ("10,11"). Both produce the same request.
* **MCP `hooppy_import_search_post`: when every post of a batch fails,** the error now carries the `per_post` record of what was attempted.

* **BEHAVIOUR CHANGE — Rewrite/Import are now resolve+publish compositions (client-side loop)**: `RewriteSearchPost` and `ImportSearchPost` no longer send a single server-side batch request with comma-joined ids. Instead, each scraped post ID is resolved via `ResolveSearchPost` (GET /posts-search/{id}/edit?as_copy=1) and published via `PublishPost` (POST /posts with as_copy=1) in a client-side loop. This fixes the server's batch-specific defects: the batch form auto-copied text/attachments server-side (form-dependent behaviour), while the single form did not — the client-side loop gives each post its own original text and attachments regardless of batch size. The `payload.Attachments` field is now ignored by Rewrite/Import (the resolve step fills attachments); `payload.Texts` is read only by Rewrite (single-post override) and ignored by Import. The `--post-ids` help text for `search rewrite` and `search import` is updated to reflect this. Batch `search import` now exits 2 (partial) when some posts succeed and some fail, following the repo convention (0=complete, 1=error, 2=partial); each failed post is named on stderr. The batch stdout shape for `search import` is `{"strip_vk_markup":bool,"per_post":[{search_post_id,status,post_id,error}]}` (the `strip_vk_markup` wrapper key is KEPT — the CLI `runImport` path still emits it; the per-post array is the shape contract).

* **BEHAVIOUR CHANGE — batch partial failure no longer discards posts**: `RewriteSearchPost` and `ImportSearchPost` now return a populated `*PostIDResponse` (with every id that landed) alongside a typed `*PartialPostError` when a batch completes some posts but fails on others. Previously a per-post failure returned `nil, fmt.Errorf(...)`, discarding `resp.IDs` — a caller's only recourse was a re-run, which duplicates the already-published posts. The single-post path (SearchPostID scalar) returns a plain wrapped error with a nil result on failure, matching the pre-batch contract. The CLI `search rewrite` prints the partial result to stdout and exits 2; the MCP tools return `{result, partial_error}` JSON. See `PartialPostError` for the three-outcome distinction (nil=complete, *PartialPostError=partial, other error=total failure).

* **BEHAVIOUR CHANGE — batch+Texts broadcast guard**: `RewriteSearchPost` with `SearchPostIDs` (batch) and a non-empty `Texts` now errors before any request. A batch+Texts would broadcast one text across all N posts, silently overwriting each post's resolved text — the exact thing the MCP error message called impossible. The single-post path (SearchPostID scalar) is the legitimate text-override case and is allowed. The guard lives in `resolvePublishBatch` (the single choke point every Rewrite/Import path passes through).

* **`--no-attachments` on `search rewrite`**: the `--no-attachments` flag is restored on `search rewrite` (it was lost in the collapse). It strips all attachments from the resolved content before publishing (text-only post). The `NoAttachments` field on `CopySearchPostPayload` threads through to `resolvePublishBatch`; the MCP `hooppy_rewrite_search_post` and `hooppy_import_search_post` tools gain a `no_attachments` parameter.

* **`warnPostHygiene` batch message fixed**: the VK-markup warning no longer mentions "N import calls instead of 1 batch call" — after the resolve+publish collapse, every post (single or batch) is already its own POST /posts call, so stripping VK markup changes nothing about the request count. The `batch` parameter is dropped (the flag is free in both modes).

* **New primitives: `ResolveSearchPost` + `PublishPost`**: `ResolveSearchPost(ctx, searchPostID int) (SourceContent, error)` fetches a scraped post's text + attachments via GET /posts-search/{id}/edit?as_copy=1 and maps the read-shape attachments to the write-shape (photo+video → single {type:"photos"} attachment; other types pass through; unknown kinds fail-closed with an error). `PublishPost(ctx, content SourceContent, target PublishTarget) (*PostIDResponse, error)` publishes via POST /posts with as_copy=1. These are the corrected primitives the copy family now composes; direct callers can use them for full control over the resolve→publish path. `SourceContent` carries `Texts` + `Attachments` (write-shape); `PublishTarget` carries the publication parameters (when_type, how_type, pages, schedules, date).

### Added

* **Batch rewrite/import of scraped posts**: `CopySearchPostPayload` gains `SearchPostIDs []int` for batch operations. `RewriteSearchPost` and `ImportSearchPost` iterate the slice in CALLER ORDER, resolving and publishing each post independently (client-side loop). `SearchPostID int` is kept (public tagged field — removing it would be a breaking change); precedence is enforced: `SearchPostIDs` wins when non-empty, `SearchPostID` is used when the slice is empty, both set is an error (ambiguous), both empty is an error before any request (nothing to publish). Every element of `SearchPostIDs` must be positive (`id > 0`) — a zero or negative is rejected with the offending index, matching the scalar path; duplicates are KEPT (the same source post in two schedule slots may be intentional). CLI: `--post-ids` (comma-separated) added to `search rewrite` and `search import` alongside the existing `--post-id`; passing both is rejected with a clear message. MCP: `search_post_ids` added to `hooppy_rewrite_search_post` and `hooppy_import_search_post`, parsed STRICTLY — any unparseable element errors naming the token.

* **Retry for transient failures (429/5xx)**: opt-in retry for GET and DELETE requests via `Config.RetryOptions` (uses `go-kit/retry`). POST and streaming uploads NEVER retry (non-idempotent). Context is the sole deadline authority. `MaxElapsedTime` defaults to 30s. `APIError.RetryAfter` parsed from the `Retry-After` header (RFC 7231: seconds + HTTP-date).
* **HTTP client configurability**: `Config.HTTPClient` lets callers inject a pre-configured `*http.Client` (custom transport, pool sizing, TLS, proxies). Follows the go-kit `WithHTTPClient` pattern.
* **Schedule CRUD (UNDOCUMENTED)**: `CreateSchedule`, `UpdateSchedule`, `DeleteSchedule` via POST/PUT/DELETE `/posts/schedules[/{id}]`. Discovered via API probing — not in OpenAPI spec v0.1.0. `SchedulePayload` with 34 required fields; `NewSchedulePayload(name)` provides sensible defaults.
* **Project CRUD (UNDOCUMENTED)**: `CreateProject`, `UpdateProject`, `DeleteProject` via POST/PUT/DELETE `/posts/projects[/{id}]`. `ProjectPayload` with 56 required fields; `NewProjectPayload(name, pageID)` provides sensible defaults.
* **Watermarks CRUD (UNDOCUMENTED)**: `ListWatermarks`, `CreateWatermark`, `UpdateWatermark`, `DeleteWatermark` via GET/POST/PUT/DELETE `/watermarks[/{id}]`. `WatermarkPayload` with 6 fields (name, file, space, position, opacity, size).
* **Proxies CRUD (UNDOCUMENTED)**: `ListProxies`, `CreateProxy`, `UpdateProxy`, `DeleteProxy` via GET/POST/PUT/DELETE `/proxies[/{id}]`. `ProxyPayload` with 5 fields (name, ip, port, login, password).
* **User profile (UNDOCUMENTED)**: `GetUser` via GET `/users/me`. Sensitive fields (api_token, ord, passwords) intentionally excluded from the `User` struct.
* **Notifications (UNDOCUMENTED)**: `ListNotifications` via GET `/notifications`.
* **Posts search / collection (UNDOCUMENTED)**: `ListSearchPosts`, `ListSourceResources`, `GetParsingForm`, `StartParsing`, `StopParsing`, `ResolveSearchPost`, `PublishPost`, `RewriteSearchPost`, `ImportSearchPost`, `GetSearchPostEdit` via GET `/posts-search`, GET `/posts-search/source-resources`, GET `/posts-search/parsing/form`, POST `/posts-search/parsing/start`, DELETE `/posts-search/parsing`, GET `/posts-search/{id}/edit`, POST `/posts` (with `as_copy=1`). Scrape posts from external social media pages (VK, Instagram, etc.) and filter by text, date, source, metrics (likes, views, comments, reposts, involvement) and content types. `ListSearchPosts` supports sorting (`sort_by`/`sort_direction`) for metric ranking (likes|views|reposts|comments|involvement) and content filters (`photos_amount`/`video_duration`/`content_types`/`content_types_exclude`); the `min_*` metric threshold fields are NOT server-side filters and now error (see #63 below). `ResolveSearchPost` fetches a scraped post text + attachments via GET /posts-search/{id}/edit?as_copy=1 and maps them to the write shape; `PublishPost` publishes via POST /posts with as_copy=1. `RewriteSearchPost` and `ImportSearchPost` are thin compositions of resolve+publish (client-side loop per post ID). `SearchPostEditAttachments` helper groups photo AND video attachments into a single {type:"photos"} entry (also used by `UpdatePostText`).
* **Post update (UNDOCUMENTED)**: `UpdatePost` via PUT `/posts/{id}`. Accepts the same payload types as `CreatePost`.
* **Page disconnect (UNDOCUMENTED)**: `DisconnectPage` via DELETE `/accounts/pages/{id}`. Idempotent.
* **Cross-posting (UNDOCUMENTED)**: 15 methods for alternative post creation modes via PUT `/posts/{mode}`: `SearchPosts`, `CopyPost`, `SourcesPost`, `ImportPost`, `CrossPost`, `RewritePost`, `TranslatePost`, `QueuePost`, `DraftPost`, `TemplatePost`, `RSSPost`, `FeedPost`, `TagPost`, `WatermarkPost`, `BatchPost`. All accept the same payload as `CreatePost` and return `{"id":...}`.
* **MCP tools**: 23 new tools (total 36): `hooppy_create_project`, `hooppy_update_project`, `hooppy_create_schedule`, `hooppy_update_schedule`, `hooppy_update_post`, `hooppy_get_user`, `hooppy_list_watermarks`, `hooppy_create_watermark`, `hooppy_update_watermark`, `hooppy_delete_watermark`, `hooppy_list_proxies`, `hooppy_create_proxy`, `hooppy_update_proxy`, `hooppy_delete_proxy`, `hooppy_list_notifications`, `hooppy_disconnect_page`, `hooppy_list_search_posts`, `hooppy_list_source_resources`, `hooppy_parsing_status`, `hooppy_start_parsing`, `hooppy_stop_parsing`, `hooppy_rewrite_search_post`, `hooppy_import_search_post`.
* **CLI commands**: 23 new subcommands covering all new endpoints: `user`, `watermarks {list,create,update,delete}`, `proxies {list,create,update,delete}`, `notifications`, `projects {create,update,delete}`, `schedules {create,update,delete}`, `pages disconnect`, `posts update`, `posts crosspost` (all 15 cross-posting modes via `--mode`), `search {sources,posts,status,parse,stop,rewrite,import}`.
* **CrossPostWithMode**: generic dispatcher method for cross-posting — accepts `CrossPostMode` enum + any post payload. The mode-specific methods (`SearchPosts`, `CopyPost`, etc.) are thin wrappers around it.

### Changed

* **BEHAVIOUR CHANGE — `search stop` exit codes now distinguish three outcomes** (#114). Previously the command printed `{"success":true}` and exited `0` unconditionally, because it reported the DELETE's own body — which the server answers `{"success":true}` for even when nothing was cancelled. It now reports the OBSERVED parsing state, re-read from `parsing_status` after the cancel: `0` = observed idle, `1` = the DELETE itself failed, `2` = the stop was accepted but parsing is not yet idle, or could not be confirmed. **This is the change most likely to break working automation.** A stop is asynchronous server-side — this repo's own measurement records the stop sent at 6.2 s and idle at 11.2 s — and the confirmation re-reads immediately, so on a genuinely running parse the normal outcome is now exit `2`. A wrapper doing `hooppy search stop || alert` will alert on the healthy path; one testing `-eq 1` will stop catching real failures. Treat `2` as "accepted, poll `search status` to confirm the transition".
* **BEHAVIOUR CHANGE — `StopParsing` returns an error on a 2xx `{"success":false}`.** The method now reads the response body, so the universal success gate fires where it previously returned `nil` regardless of what the server said. Library consumers that ignored the error because it was never non-nil will start seeing one.
* **BEHAVIOUR CHANGE — `--when-type` defaults to 3 (by schedule) on `search copy` and `search rewrite`,** where it previously defaulted to 1 (publish now). Combined with the guard requiring `--schedules` for when-type 3, a script relying on the old default to publish immediately to pages now fails with a message naming the flag rather than publishing. The direction is deliberate: an irreversible publish should be opt-in, not what a forgotten flag selects. Pass `--when-type 1` explicitly to restore the previous behaviour.
* **BEHAVIOUR CHANGE — three library methods now refuse a contradictory schedule/when-type combination** (#111). `CopySearchPost`, `RewriteSearchPost` and `ImportSearchPost` previously carried only the converse guard (when-type 3 with no schedules). An external consumer passing `SchedulesIDs` together with `publication_when_type: 1` reached the wire with both intents named and the server resolved the contradiction on its own — usually by publishing to pages immediately. All three now return an error before issuing any request. Source-compatible; behaviour-changing for anyone who was relying on the previous (misread) publish.
* **BEHAVIOUR CHANGE — MCP rejects an omitted `publication_when_type`.** On `hooppy_copy_search_post` and `hooppy_rewrite_search_post` the field's zero value previously fell through to the publish-to-pages-now branch, so an agent that simply left the field out published irreversibly. Any value outside `{1,2,3}` is now refused, with a message for `0` that names the omission specifically. An existing agent prompt that omitted the field now gets a hard error instead of a publish. Related: `hooppy_stop_parsing` no longer returns a tool error while a stop is still settling — it returns state (`is_parsing_in_progress: true`), because an agent reads a tool error as "retry" and a retried stop cancels a job started in the interim. An agent flow keyed on the error result changes behaviour.
* **BEHAVIOUR CHANGE — `schedules update --name` no longer forces the schedule active** (#88): the CLI `schedules update` `--state` flag default moved from `1` to `0`. Previously a name-only update (`hooppy schedules update <id> --name X`) silently forced `state=1` (active) on every call, because the old default populated the `state` override. Now `--state=0` means "leave unchanged" — the read-modify-write omits the `state` override entirely, so a name-only change preserves the schedule's existing active/deferred/stopped state. This is the correct behaviour for a read-modify-write (the point is to change only what the caller asked for), but it is a semantic change to a flag default: someone scripting `schedules update --name X` today gets a different outcome than before — the schedule keeps its prior state instead of being forced active. Pass `--state=1` explicitly to keep the old behaviour. The MCP `hooppy_update_schedule` tool and the library `UpdateScheduleFromEdit` helper were already state-omitting and are unchanged.
* `APIError` struct gains a `RetryAfter time.Duration` field (additive, zero value = no behavior change).
* `Schedule` struct expanded with `UserID`, `Position`, `State`, `StopDate`, `StartDate`, `IsDeleted`, `PublicationHowType`, `PublicationWhereType` fields (additive, omitempty).
* `ScheduleResponse` includes `Success` bool field (returned by DELETE).
* **Source ID corrections** (merged from two vendor web bundles, cross-checked against live accounts): `SourceInstagram` moved 29 → 7, `SourceMax` moved 33 → 28. `SourceTelegram` (id 9) `String()` changed from `"telegram_channel"` → `"telegram"` (the vendor bundle name). `SourceTelegramChan` is kept as a `// Deprecated` alias for `SourceTelegram` (same value 9) so consumers compiled against v1.0.0 continue to compile — the old constant name is removed from the preferred spelling but not from the API surface. No external consumers are known today, but the value changes are breaking for any consumer comparing against the numeric values or matching the `"telegram_channel"` string, so they are recorded here explicitly.
* **BEHAVIOUR CHANGE — `ListSearchPosts` metric threshold filters now error** (#63, #65): the five `min_*` fields on `SearchPostsFilter` (`MinLikes`, `MinViews`, `MinComments`, `MinReposts`, `MinInvolvement`) are NOT server-side filters — the Hooppy API silently ignores them and returns an unfiltered result set that looks filtered. `ListSearchPosts` now refuses any non-zero value (including negatives) with an error before issuing a request, pointing the caller at `SortBy` (likes|views|reposts|comments|involvement), which does work server-side. The fields stay on the struct (source-compatible — existing code still compiles), but this is BEHAVIOUR-CHANGING: a consumer that previously called `ListSearchPosts` with `MinViews: 100` got a result set and now gets an error. Under `release-please` this ships as a `fix:` patch bump; callers must remove the `min_*` arguments and switch to `SortBy`. The CLI flags (`--min-likes`, etc.) and MCP tool fields are kept and now error with an explanation.
* **BEHAVIOUR CHANGE — phantom filter parameters now error** (#67, #73): five query parameters the client sent, the server accepted and dropped, and the caller got an unfiltered result set that looked filtered — the same defect class as the `min_*` fields above, on two more endpoints. On `/posts-search` (ListSearchPosts): `source_id`, `source_resource_id`, and `owner_id` are accepted and silently ignored (measured by returned row content, not `total_rows` which caps at 10000 — `source_id=7`/Instagram returns rows whose own `source_id` is 1; `source_resource_id=2228`/Instagram-only returns rows with `source_id: [1]`; a real `owner_id` returns four different owners). On `/posts` (ListPosts): `page_id` and `account_id` are accepted and silently ignored (an impossible id returns the full collection). Both methods now refuse any non-zero value with an error before issuing a request, pointing the caller at the working filters on each endpoint (`/posts-search` → `source_type`, `content_types`, `photos_amount`, `video_duration`, `text`; `/posts` → `schedule_id`, `source_id`, `project_id`). The fields stay on the structs (source-compatible) and the CLI flags / MCP tool fields are kept with updated help text saying the parameter is not server-side — a flag that explains itself beats one that lies. Note `source_id` is phantom on `/posts-search` and works on `/posts` — same name, two endpoints, opposite behaviour — so the fix is per-endpoint, never per-name. A reflection-based test (`TestPhantomFilterSweep`) now enumerates every field of all four list-filter structs (`SearchPostsFilter`, `ListPostsFilter`, `ListAccountsFilter`, `ListPagesFilter`) and fails if a new field is added without being classified as `works` or `phantom`. The gate forces a CLASSIFICATION, not a VERIFICATION: a new field can be marked `works` with a trivially-passing wire assertion and still be phantom in production — what it guarantees is that no new field ships UNCLASSIFIED. The classification itself must be earned by a differential measurement: run the endpoint WITH the filter, WITHOUT it, and with a DIFFERENT valid value, then judge by RETURNED ROW CONTENT (not `total_rows`, which caps at 10000); a field is `works` only if the three runs return three distinguishable result sets. Two method notes that cost a wrong answer in characterising this issue are recorded in the `ListSearchPosts` and `ListPosts` doc comments: (1) `total_rows` caps at 10000, so judge by row content; (2) an impossible enum value is not a probe — the server ignores an unrecognised enum rather than matching nothing, so use a different valid value to prove a filter works.

### Fixed

* **TOCTOU in `openFileForUpload`** (#40): file is now opened BEFORE the stat/size check (was stat-then-open, allowing symlink swap between calls).
* **Goroutine leak in `doMultipartStream`** (#41): `pr.Close()` is now called on `NewRequestWithContext` failure to unblock the writer goroutine (was leaking on the request-build error path).
* **`parseMetricFloat`/`parseMetricInt` silent 1000×-wrong value on a decimal comma** (#65): the accessors stripped commas before `ParseFloat`/`Atoi`, so a decimal-comma string from the vendor's Russian locale (`"0,520"` = the ratio 0.520) silently became `520.0` with `err==nil`, and `"1,2,3"` became `123` on the int path — the exact silent-wrongness class these accessors exist to prevent. The shape is now validated BEFORE stripping: only a plain decimal or a comma-thousands-grouped number is accepted; a leading-zero head followed by a comma (`"0,520"`), non-thousands-grouped commas (`"1,2,3"`, `"3,14"`), and other-locale separators (`"1 234"`, `"1.234,56"`) return an error.
* **Negative metric thresholds fell through the refusal guard** (#65): the guard used `> 0`, so a caller passing `-1` (directly, or from a computed threshold like `avg-stddev` going negative) took neither branch — no error, no parameter, an unfiltered result while the help stated the flag errors. The guard now fires on `!= 0` for the four ints and the float.
* **BEHAVIOUR CHANGE — negative page/ID filters now error across all list endpoints** (#65): every list endpoint that took a page or ID filter gated on `> 0` had the same silent-negative hole — a negative took neither branch (no error, no parameter), so the server returned an unfiltered or first-page result that looked filtered. `ListAccounts`, `ListPages`, `ListPosts`, `ListSearchPosts`, `ListProjects`, `ListSchedules`, `ListWatermarks`, and `ListNotifications` now reject negative page/ID values with an error before any request is issued; zero stays the unset sentinel. This is BEHAVIOUR-CHANGING for consumers that previously passed a negative (e.g. `--page -1` via the CLI's signed `IntVar`, or a computed `page-1` that underflowed): they got a result set and now get an error. Under `release-please` this ships as a `fix:` patch bump; callers must pass 0 (or omit) to leave a filter unset.
## [1.4.2](https://github.com/anatolykoptev/go-hooppy/compare/v1.4.1...v1.4.2) (2026-12-12)


### Fixed

* **client:** do not retry the Elasticsearch result-window wall ([#199](https://github.com/anatolykoptev/go-hooppy/issues/199)) ([10e6d1e](https://github.com/anatolykoptev/go-hooppy/commit/10e6d1e5eda22e463579ab15d1d5f94046f6dd40))
* **posts:** refuse a publish-at post update when its publication_date cannot be recovered ([#201](https://github.com/anatolykoptev/go-hooppy/issues/201)) ([9026e7d](https://github.com/anatolykoptev/go-hooppy/commit/9026e7d985ca46f098911f937dd141eec85ea693))
* **recorder:** order-independent array union, type-conflict warning, no-scalar fixed-point refusal ([#194](https://github.com/anatolykoptev/go-hooppy/issues/194)) ([c903de9](https://github.com/anatolykoptev/go-hooppy/commit/c903de9a3cdb0b26a31183c40b7400391316adb2))


### Changed

* **list:** one generic walk for the ListAll*WithTotal loops ([#198](https://github.com/anatolykoptev/go-hooppy/issues/198)) ([af577c6](https://github.com/anatolykoptev/go-hooppy/commit/af577c68972c44b93c7e2096b29ca21581956f11))


### Documentation

* **cli:** document the exit-code convention and pin it ([#200](https://github.com/anatolykoptev/go-hooppy/issues/200)) ([12f9289](https://github.com/anatolykoptev/go-hooppy/commit/12f9289449265b2bbdb868945edd7a001bd3b05b))

## [1.4.1](https://github.com/anatolykoptev/go-hooppy/compare/v1.4.0...v1.4.1) (2026-12-07)


### Documentation

* bring repository documents up to the repo-standards set ([#187](https://github.com/anatolykoptev/go-hooppy/issues/187)) ([162ec70](https://github.com/anatolykoptev/go-hooppy/commit/162ec70c5d579167616b0bf312b0f78e63d7ea14))

## [1.4.0](https://github.com/anatolykoptev/go-hooppy/compare/v1.3.0...v1.4.0) (2026-11-06)


### Added

* **ops:** posts delete/move/get-edit on the shared op layer ([#164](https://github.com/anatolykoptev/go-hooppy/issues/164), [#165](https://github.com/anatolykoptev/go-hooppy/issues/165), [#167](https://github.com/anatolykoptev/go-hooppy/issues/167), [#172](https://github.com/anatolykoptev/go-hooppy/issues/172)) ([#180](https://github.com/anatolykoptev/go-hooppy/issues/180)) ([3a18468](https://github.com/anatolykoptev/go-hooppy/commit/3a1846891f8bc2a7b16aeeabce0edab8892a1456))

## [1.3.0](https://github.com/anatolykoptev/go-hooppy/compare/v1.2.2...v1.3.0) (2026-11-04)


### Added

* **schedules:** add delete-after flags, show, and list --repeated ([#157](https://github.com/anatolykoptev/go-hooppy/issues/157)) ([27ab8c6](https://github.com/anatolykoptev/go-hooppy/commit/27ab8c6e3e77567e203deb44ae0a5c35c9a649ae))


### Fixed

* **mcp:** closed, valid input schema on every tool ([#177](https://github.com/anatolykoptev/go-hooppy/issues/177)) ([3f4d0fc](https://github.com/anatolykoptev/go-hooppy/commit/3f4d0fcaf7ba31024e9f2ebe2e34dcc0abdd64c8))
* **schedules:** refuse empty or mismatched /edit state before acting ([#158](https://github.com/anatolykoptev/go-hooppy/issues/158)) ([#160](https://github.com/anatolykoptev/go-hooppy/issues/160)) ([54100cc](https://github.com/anatolykoptev/go-hooppy/commit/54100cc6a5d6ebc5ce941cc7c97e6a52b03e6d1a))


### Changed

* **ops:** one shared builder for search copy/rewrite/import ([#139](https://github.com/anatolykoptev/go-hooppy/issues/139), [#140](https://github.com/anatolykoptev/go-hooppy/issues/140), [#141](https://github.com/anatolykoptev/go-hooppy/issues/141), F-7) ([#179](https://github.com/anatolykoptev/go-hooppy/issues/179)) ([09f49ed](https://github.com/anatolykoptev/go-hooppy/commit/09f49ed7317f9a9580234fff7b00b356589dddeb))
* **ops:** shared operation layer for CLI and MCP, piloted on schedules update ([#176](https://github.com/anatolykoptev/go-hooppy/issues/176)) ([87cbf5b](https://github.com/anatolykoptev/go-hooppy/commit/87cbf5b6cbdab29654c1da67cf54f7d7c56f3315))


### Documentation

* **api:** official API reference sync + posts where ([#178](https://github.com/anatolykoptev/go-hooppy/issues/178)) ([da436d8](https://github.com/anatolykoptev/go-hooppy/commit/da436d8e413f7a3ff4003e94b9e1c3b1b9b824e8))

## [1.2.2](https://github.com/anatolykoptev/go-hooppy/compare/v1.2.1...v1.2.2) (2026-10-10)


### Fixed

* **mcp:** back to stateless + go-mcpserver v0.21.0 (MCP 2026-07-28) ([#155](https://github.com/anatolykoptev/go-hooppy/issues/155)) ([a12f42b](https://github.com/anatolykoptev/go-hooppy/commit/a12f42b61ff3ace687b242cb44d2ffa14efafc80))

## [1.2.1](https://github.com/anatolykoptev/go-hooppy/compare/v1.2.0...v1.2.1) (2026-10-08)


### Fixed

* **mcp:** enable stateful sessions for standalone GET stream ([#153](https://github.com/anatolykoptev/go-hooppy/issues/153)) ([e8ba500](https://github.com/anatolykoptev/go-hooppy/commit/e8ba500769e45d282d517467709f38901bd0341d))

## [1.2.0](https://github.com/anatolykoptev/go-hooppy/compare/v1.1.2...v1.2.0) (2026-08-01)


### Added

* collapse the copy family onto the one path the vendor maintains ([737a3db](https://github.com/anatolykoptev/go-hooppy/commit/737a3dbb72b6f08a40173e91eaecc4932540fa76))
* cross-posting rule engine read surface, with fixtures recorded instead of guessed ([f1f2679](https://github.com/anatolykoptev/go-hooppy/commit/f1f2679b5fd3f2165ea2498bd6f13407ad945171))
* posts move ([#105](https://github.com/anatolykoptev/go-hooppy/issues/105)) + schedules queue ([#106](https://github.com/anatolykoptev/go-hooppy/issues/106)) ([#116](https://github.com/anatolykoptev/go-hooppy/issues/116)) ([96f872a](https://github.com/anatolykoptev/go-hooppy/commit/96f872a642d929ae875104a9497fa22a3e40edaf))
* refuse the flag combinations that publish irreversibly, and report what stop actually observed ([bb112a2](https://github.com/anatolykoptev/go-hooppy/commit/bb112a288e73f7ca14d1915a5cace90432d0cc77))


### Fixed

* --all/--page on every list command, with retry enabled and the ES result-window wall handled ([#126](https://github.com/anatolykoptev/go-hooppy/issues/126)) ([50afcbf](https://github.com/anatolykoptev/go-hooppy/commit/50afcbf344c94eb3d64d1628ee2093748ba205f2))
* a nil error must mean the operation happened, not that a 2xx decoded ([#134](https://github.com/anatolykoptev/go-hooppy/issues/134)) ([4fea0fc](https://github.com/anatolykoptev/go-hooppy/commit/4fea0fc26d2b76409682605feaaeca0affb51d4a))
* keep the v1 call form compiling for the two listers that gained a page ([fcf454d](https://github.com/anatolykoptev/go-hooppy/commit/fcf454da6f90a9e849a1a81d323502020df19fb3))
* point StopParsing at /posts-search/parsing/stop so it actually cancels ([#113](https://github.com/anatolykoptev/go-hooppy/issues/113)) ([4b48c72](https://github.com/anatolykoptev/go-hooppy/commit/4b48c72853dec47fac7d8eb0106bdf565eed2106))
* posts_by_days is a map of day OBJECTS, and empty arrives as a JSON list ([#119](https://github.com/anatolykoptev/go-hooppy/issues/119)) ([7ce61ed](https://github.com/anatolykoptev/go-hooppy/commit/7ce61ed9809f7591b6761c23745b4b0f25e05eea))

## [1.1.2](https://github.com/anatolykoptev/go-hooppy/compare/v1.1.1...v1.1.2) (2026-07-30)


### Fixed

* emit dd.mm.yyyy strings for parsing date_from/date_to on the wire ([#99](https://github.com/anatolykoptev/go-hooppy/issues/99)) ([e980ec1](https://github.com/anatolykoptev/go-hooppy/commit/e980ec16e4edc867523c3b824521f28e482072cb))
* give every cobra command an explicit arity so junk positionals error ([#95](https://github.com/anatolykoptev/go-hooppy/issues/95)) ([07db1e5](https://github.com/anatolykoptev/go-hooppy/commit/07db1e5311b95d5159f46c3aac8636d171076cf8)), closes [#77](https://github.com/anatolykoptev/go-hooppy/issues/77)

## [1.1.1](https://github.com/anatolykoptev/go-hooppy/compare/v1.1.0...v1.1.1) (2026-07-29)


### Fixed

* force every call site to declare retry eligibility, so creates can never retry ([#91](https://github.com/anatolykoptev/go-hooppy/issues/91)) ([7743dda](https://github.com/anatolykoptev/go-hooppy/commit/7743ddaf8a3f1ac79c084e4face6e3f0eade49a5))

## [1.1.0](https://github.com/anatolykoptev/go-hooppy/compare/v1.0.0...v1.1.0) (2026-07-29)


### Added

* add attachment helpers for all UI-supported types ([232ddd9](https://github.com/anatolykoptev/go-hooppy/commit/232ddd9a2f294477ca3c876b086fbf0db86db80c))
* add metric sorting and filtering to ListSearchPosts ([536d6b5](https://github.com/anatolykoptev/go-hooppy/commit/536d6b51dc71c412bd2dc37921aed279959b0587))
* add RewriteSearchPost + ScrapedPhotoAttachment helper ([#44](https://github.com/anatolykoptev/go-hooppy/issues/44)) ([50ccfab](https://github.com/anatolykoptev/go-hooppy/commit/50ccfabef417a8b3773664eb40ab4b579200c453))
* batch copy/rewrite/import of scraped posts via the ids wire field ([#71](https://github.com/anatolykoptev/go-hooppy/issues/71)) ([bd514dc](https://github.com/anatolykoptev/go-hooppy/commit/bd514dc4e742d57aaecff7a94bbeb42027d7229b))
* **cli:** expose all undocumented endpoints as CLI subcommands ([#36](https://github.com/anatolykoptev/go-hooppy/issues/36)) ([ba2ef1d](https://github.com/anatolykoptev/go-hooppy/commit/ba2ef1d1f604586103987fde6e8fd9462eb28d0e))
* detect VK markup and ad disclosures on import, opt-in --strip-vk-markup ([#83](https://github.com/anatolykoptev/go-hooppy/issues/83)) ([f64b994](https://github.com/anatolykoptev/go-hooppy/commit/f64b9942f99dbdad445ace58d56d8fb96dad8ea9))
* full undocumented API surface — watermarks/proxies/user/notifications/cross-posting ([356ea49](https://github.com/anatolykoptev/go-hooppy/commit/356ea49538be88ad1f0df891b3f150f86a38ecb5))
* hooppy doctor — surface publication failures the accounts API hides ([#64](https://github.com/anatolykoptev/go-hooppy/issues/64)) ([e26f556](https://github.com/anatolykoptev/go-hooppy/commit/e26f5566536e82ad48b26f9f44dadb7fa445d79e))
* model all GET /posts fields so posts list answers the question ([#72](https://github.com/anatolykoptev/go-hooppy/issues/72)) ([0ceed0f](https://github.com/anatolykoptev/go-hooppy/commit/0ceed0f727477796568d14a8c87e48c80a57d665))
* opt-in retry for 429/5xx (GET/DELETE) + HTTP client configurability ([547273f](https://github.com/anatolykoptev/go-hooppy/commit/547273f537fa8d8c91392f4184bfa928ea97255d))
* opt-in retry for 429/5xx (GET/DELETE) + HTTP client configurability ([3c5fe26](https://github.com/anatolykoptev/go-hooppy/commit/3c5fe2697ccc000f0c82f75fca5badc4f0e447e3))
* posts search / collection — collect posts from external social media pages ([#43](https://github.com/anatolykoptev/go-hooppy/issues/43)) ([24c127d](https://github.com/anatolykoptev/go-hooppy/commit/24c127dfefec37dca96d855c648727a28b22475b))
* preserve attachments by default in rewrite, add --no-attachments ([8cbace7](https://github.com/anatolykoptev/go-hooppy/commit/8cbace73b2a42b332972abd8fbaa308a69effb11))
* report the assigned publication slot, and read the schedule times the API hides ([#76](https://github.com/anatolykoptev/go-hooppy/issues/76)) ([2caf776](https://github.com/anatolykoptev/go-hooppy/commit/2caf776a37a6c1f21b6bd72a523e6b9451dcc62e))
* schedule CRUD + project delete/update (undocumented endpoints) ([3551a04](https://github.com/anatolykoptev/go-hooppy/commit/3551a045971907463597b2ff74717b3d0f5bdd8f))
* schedule CRUD + project delete/update (undocumented endpoints) ([028c22a](https://github.com/anatolykoptev/go-hooppy/commit/028c22addf5647044c35e418e0c360fab1e7a26c))


### Fixed

* enforce max batch delete limit (1000 IDs) + reject empty batch ([#31](https://github.com/anatolykoptev/go-hooppy/issues/31)) ([448a6fc](https://github.com/anatolykoptev/go-hooppy/commit/448a6fc162f0a3a98e495abdcc34b5a373d0cf44))
* guard the schedule create invariant, make schedule writes full-state ([#88](https://github.com/anatolykoptev/go-hooppy/issues/88)) ([623c843](https://github.com/anatolykoptev/go-hooppy/commit/623c843ec6daaf523cfa3f72e7a33394858a2a99))
* JWT expiry pre-validation + clear empty-token error message ([#29](https://github.com/anatolykoptev/go-hooppy/issues/29)) ([46cdbf4](https://github.com/anatolykoptev/go-hooppy/commit/46cdbf48c26f63ab1a27b10ae45aa387e3347bb3))
* list pagination off-by-one, UpdatePostText page-target wipe, search import ([#47](https://github.com/anatolykoptev/go-hooppy/issues/47)) ([4fa9ccf](https://github.com/anatolykoptev/go-hooppy/commit/4fa9ccf129928fa90757fc3caf9d7b929324db92))
* **mcp:** add schedule-safe hooppy_update_post_text, warn on hooppy_update_post ([#79](https://github.com/anatolykoptev/go-hooppy/issues/79)) ([9a9c071](https://github.com/anatolykoptev/go-hooppy/commit/9a9c07137c4f58c2613d37d96985c15fc64e2703))
* PostPublishByProjectPayload requires schedules_ids + MCP attachments ([598462b](https://github.com/anatolykoptev/go-hooppy/commit/598462bef7d279254d38913c6c97737352d54fb9))
* PostPublishByProjectPayload requires schedules_ids + MCP attachments ([c435e65](https://github.com/anatolykoptev/go-hooppy/commit/c435e657710d54331da7dcc91aaa14798e319296))
* refuse phantom metric filters, add video_duration, parse metric strings ([#65](https://github.com/anatolykoptev/go-hooppy/issues/65)) ([efc1996](https://github.com/anatolykoptev/go-hooppy/commit/efc19969a50337dbb13f90fe579f3662024bbf28))
* remove omitempty from attachments field in post payloads ([64cd32a](https://github.com/anatolykoptev/go-hooppy/commit/64cd32a176b6920b40903e91071e0a5322544b6e))
* remove omitempty from attachments field in post payloads ([4af42ad](https://github.com/anatolykoptev/go-hooppy/commit/4af42adf8525c06d7955b7e97909979c7b35cf5a))
* resolve all 5 repo-review-council bugs ([#37](https://github.com/anatolykoptev/go-hooppy/issues/37)-[#41](https://github.com/anatolykoptev/go-hooppy/issues/41)) ([#42](https://github.com/anatolykoptev/go-hooppy/issues/42)) ([b9a8b2e](https://github.com/anatolykoptev/go-hooppy/commit/b9a8b2e3f8d0cf43f18afbd5be2006e16f1c5cfa))
* rewrite uses POST /posts with as_copy=1 + GetSearchPostEdit for photos ([aede865](https://github.com/anatolykoptev/go-hooppy/commit/aede86513c13e96019aa6c536fda0fb5d5d200c8))
* streaming uploads, transport timeouts, response limits, dead code cleanup ([#27](https://github.com/anatolykoptev/go-hooppy/issues/27)) ([a08c074](https://github.com/anatolykoptev/go-hooppy/commit/a08c074c3ecd6b455916cef4ce1227a37d51eaf2))
* sweep all phantom filter parameters across endpoints ([#75](https://github.com/anatolykoptev/go-hooppy/issues/75)) ([ee84cd5](https://github.com/anatolykoptev/go-hooppy/commit/ee84cd5f8f28fdeeef9447c40346ec1912f332a0))

## 1.0.0 (2026-07-28)


### Added

* Go client library, CLI, and MCP server for Hooppy API ([03a6dc8](https://github.com/anatolykoptev/go-hooppy/commit/03a6dc89218c55a37c976eced33e0017bfa3f488))
