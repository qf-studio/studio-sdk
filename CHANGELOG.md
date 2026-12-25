# Changelog

All notable changes to this module are documented here. Format loosely
follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); this
project is `v0.x`, so breaking changes may still land in minor releases.

## [Unreleased]

### Added

- **github**: An issue can be closed with a reason. The new
  `Client.UpdateIssueStateWithReason` sends `state` and `state_reason` in one
  request, and `SyncClient.TransitionState` also accepts `closed+not_planned`
  and `closed+completed` (build them with `ProviderStateWithReason` and the
  `StateReasonNotPlanned` / `StateReasonCompleted` constants). (GH-202)

### Fixed

- **github/poller**: The overlap check now sees a path whose file name has more
  than one dot, such as `web/src/chart/Axis.test.tsx`. Before, it found no
  directory for such a path, so two issues that name only test files of one
  directory could run at the same time. (GH-205)

- **github**: `Client.ListCheckRuns` now reads all pages (100 per page). Before,
  it read only the first 30 check runs of a commit, so a required or failed
  check after them was lost. An error on any page fails the whole call, and a
  commit with more than 1000 check runs is an error, not a partial list.
  (GH-204)

- **linear**: `PRCreatedEvent.IssueID` now carries the Linear issue UUID, the
  same value as `IssueEvent.IssueID` of the run. Before, it carried the
  identifier (`ENG-123`), so a host could not match the PR event to the issue
  event on Linear. **Behavior change**: the last argument of the
  `WithOnPRCreated` callback (`issueNodeID`) is the UUID too. A host that keyed
  on the identifier must read it from `IssueEvent.SequenceID`. (GH-127)

- **github/poller**: `hasMergedWork` no longer marks an issue done from an
  unrelated merged PR whose title merely contains the bare issue number
  (e.g. `GH-162: ... $299` matching issue #299). `SearchMergedPRsForIssue`
  and `SearchMergedPRsForIssueOnBase` now inspect the returned items and
  report true only when `prReferencesIssue` matches, instead of trusting
  `total_count > 0`. When the search finds a PR that does not reference the
  issue, the poller logs an INFO line with the PR number and title and falls
  through to the branch-name leg. (GH-156)

- **slack**: Socket Mode now handles Slack's `disconnect` message before the
  empty-`envelope_id` check. `disconnect` messages (`warning`,
  `refresh_requested`, `link_disabled`) carry no `envelope_id`, so they were
  skipped with a WARN and the client only reconnected after Slack force-closed
  the socket (~10 s later). It now logs `slack: disconnect received`, emits
  `SocketEventDisconnect`, closes, and reconnects at once; an ack is written
  only when an `envelope_id` is present. The remaining missing-`envelope_id`
  WARN gains a `type` attribute. `core.MessageEvent` gains `Timestamp`, the
  platform's own event time; Slack callbacks set it from
  `actions[0].action_ts`. (GH-152)

- **linear**: `TeamID` may be either the team key or the team UUID, and both
  now work for label lookup and issue listing. `GetLabelByName` declared
  `$teamId: String!` even on its UUID branch (`team: { id: ... }`), which
  Linear rejects with `GRAPHQL_VALIDATION_FAILED` (id comparators take `ID`),
  so `Poller.Start` failed in `cacheLabelIDs` and a workspace configured with
  the team UUID never polled. The variable type now follows the filter field
  (`ID!` for a UUID, `String!` for a key). `ListIssues` and `ListIssuesSince`
  always filtered `team.key`, so a UUID `TeamID` matched zero issues; they now
  dispatch on `looksLikeUUID` the same way. (GH-144)

- **github/poller**: the `hasCompletedExecution` skip log line no longer
  always claims "completed execution exists". `sdk/core` gained
  `ExecutionCheckerV2`, an optional evolution of `ExecutionChecker` whose
  `HasCompletedExecutionReason` returns a host-supplied reason alongside the
  skip decision; the poller logs that reason verbatim (e.g.
  `reason="repick-backoff cooldown"`) and only falls back to the generic
  "completed execution exists" message when the host implements the old
  interface, or the new one with an empty reason. Deferred from pilot PR
  #5393 (pilot issue #5381 item 4). (GH-142)

  **Consumers whose `ExecutionChecker` skips re-dispatch for reasons other
  than a genuinely completed execution** (e.g. a repick-backoff cooldown)
  should implement `ExecutionCheckerV2` and bump their `studio-sdk` pin to
  get an accurate skip log line instead of maintaining their own
  workaround log line beforehand.

- **github/poller**: `prReferencesIssue` no longer treats a bare `#<n>`
  reference anywhere in a PR body as delivery of issue `n`. Previously, the
  autopilot CI-fix PR template's `- **Original Issue**: #275` metadata line
  (and incidental mentions like `Reverts PR #275`, `Refs #275`, `Follow-up to
  #275`) caused `hasMergedWork`'s branch-lookup fallback to mark issue #275
  done from an unrelated merged PR (#278) that actually delivered a
  different issue (#277). Only a `GH-<n>:` title prefix, or a closing
  keyword (`close(s/d)`, `fix(es/ed)`, `resolve(s/d)`) immediately followed
  by `#<n>`, `GH-<n>`, or a `.../issues/<n>` URL, now counts as a delivery
  claim. Follow-up to the GH-138 branch-reuse guard (#139). (GH-140)

  **Consumers pinning `studio-sdk` must bump to pick up this fix** — hosts
  polling GitHub issues via `sdk/integrations/github` may otherwise
  self-seal issues as done based on a bare `#n` mention in an unrelated
  merged PR's body.
