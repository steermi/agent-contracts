# Changelog

All notable changes to this module are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the module uses
[semantic versioning](https://semver.org/) (0.x: minor versions may break the
API).

## 0.11.0

Add `check_harness` (`activity.CheckHarnessTool`) and `propose_harness`
(`activity.ProposeHarnessTool`) to the person's own chat capabilities.
Additive; runs, follow-ups and meetings do not get them.

## 0.10.0

Flow step settings, the Zoe action and notify posts that carry a step's
answer. Additive on the wire and in digests (graphs without the new fields
keep theirs). Breaking in Go: `hint.Tier` is now an alias of
`activity.ModelTier`, whose `Valid` accepts `""` (no tier), so callers that
reject an empty tier check it themselves; `builtin.Required` also holds for
the new `steermi:zoe`. Release order: this module, then the service, then the
CLI (it reads `hint.Hint.Model` when present; older CLIs ignore it). New
compat fixture: `flow_agent.json`.

### Added

- `activity.AgentSettings` (`model` | `tier`, `effort`, `max_cost`,
  `instructions`) with `ModelTier` (`fast`, `standard`, `deep`), `Effort`
  (`off` … `max`, the hosts' catalog words), `ValidModelID` and the limits
  `MaxStepInstructions` (4000), `MaxStepCost` (1000 USD),
  `MaxModelIDBytes`. `flow.Node.Agent` carries it on agent steps and group
  members: a model or a tier (not both), an exact effort (it replaces the
  skill's declared effort and loop escalation), a per-run budget and extra
  instructions. It is a value (`omitzero`): empty settings are the zero
  value and stay off the wire; instructions are trimmed. A required node
  keeps its settings in narrower scopes.
- Built-in `steermi:zoe` (Zoe action, answer runner, required; built-in
  content 0.12.0): a step whose only task is its instructions. Validation
  issue `flow.IssueZoeInstructions` when they are missing. `builtin.ZoeID`.
- `activity.BlockerModelUnavailable` (resumable): a cloud run whose model
  cannot run. `Command.Model` on `ResumeCloud` (only from that blocker)
  sets `Run.Model`, the model the run uses from then on; successors never
  inherit it.
- `activity.Run.StartCost` (the chain's cost when the run was created,
  set by `NewRun`) and `activity.BlockerStepBudget`: a step budget bounds
  `Cost - StartCost`, never the chain's cost.
- `activity.NotifyTarget.Include` (`NotifyIncludeAnswer`): the post adds
  the summary of the run that reached the notify node.
- `hint.Step` (`Settings`, and `ModelTier`: the host's class of the step's
  model), `hint.Input.Step`, `hint.FromStep` and `hint.Hint.Model`: a
  step's tier (or its model's), model and effort (clamped to low..high) win
  over the hint rules; an explicit effort turns escalation off.
- `activity.ReadsRestricted(refs)`: whether a run's inputs read a
  restricted source, the one rule hosts use to keep such runs from writing
  or posting anywhere more widely readable.

### Changed

- `hint.Tier` is `activity.ModelTier` (one tier vocabulary); `hint.Fast`,
  `hint.Standard` and `hint.Deep` are its constants.

## 0.9.0

Notify nodes: a flow can post to a chat channel (Slack, Teams) on its way
from one step to the next. Additive: no existing graph, digest or wire
shape changes. Release order: this module, then the service (the CLI does
not use flows directly). New compat fixture: `flow_notify.json`.

### Added

- `flow.NodeNotify` (`notify`): a pass-through node like `status`. Its
  `Node.Notify` (`activity.NotifyTarget`) names a channel slot (`slot`,
  resolved by the host nearest-wins from the run's scope) or one channel
  (`channel_id`, a UUID), plus the author's optional `text` (at most
  `flow.MaxNotifyTextLength`, 500). It has one outcome, `done`; without a
  done edge the hop stops at it.
- `activity.ChannelRef` (`slot` or `channel_id`, `Validate`, `ValidSlot`):
  the one chat channel reference; `NotifyTarget` embeds it and hosts use it
  for their own channel references (routines).
- `activity.FlowHop.Notifies` (`[]activity.FlowNotify`: the node's key and
  its `NotifyTarget`): the notify nodes a hop passes, in order. Pinned like
  `Statuses`; the host queues one chat post per entry when it applies the
  hop.
- `activity.FlowRef.Slug`: the host's flow slug, set at placement like
  `Rule`/`Arm` and carried by successors on the same version
  (`flow.Resolved.Ref`). Reporting only; omitted when empty, so stored runs
  and digests are unchanged.
- Validation: a notify node needs exactly one of a slot or a channel id;
  `notify` on another node type and notify nodes in docs page flows are
  refused. Notify nodes count as decision
  nodes for cycle checks (like status and approval nodes) and edges into
  them never start automatically.

## 0.8.0

Parallel flow groups, the step context (`<flow_context>`, step results and
verdicts on upstream findings) and configurable flow limits. Breaking: see
"Changed (breaking)". Release order: this module, then the service, then the
CLI (the CLI uses `read_step_result`, new here). New compat fixtures:
`flow_context.json`, `flow_groups.json`, `group_runtime.json` and
`group_lifecycle.json`.

### Added

- Commands `StopGroup` (`stop_group`) and `ResumeGroup` (`resume_group`),
  both public. `GroupState.Check(actor, run, type, facts)` is the one rule
  for them (and refuses `Retry`/`Refine` in a stopped execution);
  `GroupState.AllowedCommands` renders a run's controls from it. A stop is
  applied to every open member (`GroupState.Open`): `Apply(StopGroup)`
  cancels the member and sets `Run.GroupStoppedBy` (`group_stopped_by`);
  `GroupStateOf` reads a stopped execution (`StoppedBy`): no member is
  ready, members that never started are skipped (`SkipStopped`) and it
  joins as failed (`Join.StoppedBy`, `stopped_by`) once the started
  members finished. `ResumeGroup` changes no run (the host starts the
  ready members) and needs `HostFacts.GroupStalled`.
- `ActedOn(runs, join)`: a join run is acted on once any run follows it
  (any state) or a person decided on it; `GroupExecution` sets
  `GroupState.JoinActed`. An acted-on join stays (`Rejoin` is false), and
  its members are fenced: `MemberSuperseded(runs, run)` for the host's
  superseded fact, and `GroupState.Check` refuses `Retry`, `Refine`,
  `DismissFinding` and `ResolveFinding` on a member with `ErrStale`.
- `GroupState.Ceiling(run)`: a member's spend ceiling, the chain's
  `MaxCost` less the execution's spend (entering run plus every member),
  split across the members still to run, so parallel members share one
  budget.
- A member created at the round or budget limit (`Waiting`,
  `BlockerRepairLimit`) fails for its group instead of holding it open.
- Validation issue `group_optional_order`: a required member may follow an
  optional one only with `when: always` (optional members never fail the
  group).
- `flow.Limits` (`MaxNodes`, `MaxGroupMembers`, `MaxLoopBody`,
  `MaxLoopIterations`) on `flow.Options`, with `flow.DefaultLimits`
  (40 / 10 / 4 / 6), `flow.CeilingLimits` (128 / 32 / 8 / 12) and
  `Limits.Effective()` (zero uses the default; every field is capped at the
  ceiling). Validation reads the effective limits instead of fixed constants.
- Step context (`activity/context.go`): `FlowContext`, `ContextFor(run,
  ContextInput)` (pure; position, inputs, path, loop ledger from round 1,
  people's decisions, siblings' scope, `more`), `ContextSettings`
  (`inputs: full|summary`, `path: summary|none`, `siblings: on|off`) with
  `DefaultContextSettings` per runner (code and findings: full inputs;
  answer: summaries), budgets (`MaxContextInputsBytes` 24 KB,
  `MaxContextPathBytes` 4 KB, `MaxContextSiblingsBytes` 2 KB,
  `MaxContextDecisionsBytes` 4 KB, `MaxFlowContextBytes` 64 KB) with
  `ContextOmitted` counts, and `RenderFlowContext` (the `<flow_context>`
  data block). `ContextInput.Ancestors` are the run's predecessors as
  the host walked them (nearest first); `CausalChain(run, ancestors)`
  keeps the causal path (earlier attempts of a step left out) and
  `UpstreamOf(run, ancestors)` the findings the run was handed (what its
  verdicts may name). After a group the input is its join run
  (`FlowContext.Joined`, `JoinedInput`); ledger steps of runs already in
  the inputs are left out (code steps kept). `GroupPosition` and `Sibling`
  place a step in a group.
- `skill.ContextKey` (`steermi-context`, optional, comma separated) and
  `Skill.Context()`: the step context a skill asks for, with tokens
  `inputs-full|inputs-summary`, `path-summary|path-none`,
  `siblings-on|siblings-off` (`activity.ParseContextTokens`). Unknown
  tokens are ignored (`path-full` among them: the path is only ever a
  summary or left out); of two tokens for one section the last wins.
  `ContextSettings.Over(base)` lays one setting on another. Precedence:
  runner default < skill front matter < the flow node's `context`
  (`node.Over(skill).For(runner)`).
- `LoopLedgerRule`: the loop ledger's dead-end rule ("An approach listed
  under an earlier round with the same red is a dead end: do not repeat it,
  or say why yours differs."), added by `RenderFlowContext` to the block's
  framing whenever `FlowContext.Loop` is not empty (hosts used to send it
  next to their own ledger block).
- `Handoff` and `HandoffOf(run, name)`: what a step leaves for later steps;
  `Handoff.Part` cuts it to `findings|summary|outputs|all`.
- `RenderStepResult(Handoff)`: the `<step_result>` data block a
  `read_step_result` call returns, framed as task data and bounded like a
  flow context's inputs (`MaxContextInputsBytes`: lowest-severity findings
  first, counted in `findings_omitted`, then long texts, then verdicts,
  decisions and outputs from the end). Every host transport returns it
  verbatim.
- `ValidateHandoff(note, verdicts, findings)`: the hand-off checks a host
  boundary can make without the run (note bounds, verdict kind, id,
  reason and distinctness, refined verdicts matched by superseding
  findings, `MaxSupersedes`); `Run.Apply` checks again against the run's
  upstream findings.
- `Run.HandoffNote` / `Command.HandoffNote` (`handoff_note`, ≤
  `MaxHandoffNoteRunes` 1000) on `submit` and `findings`.
- Verdicts on upstream findings: `FindingVerdict{finding_id, verdict:
  confirmed|dismissed|refined, reason}` on `findings` submissions
  (`Command.Verdicts`, stored as `Run.Verdicts`). `dismissed` needs a reason
  (≤ 600 runes); `refined` needs a new finding whose `supersedes` names it,
  and every `supersedes` id needs a `refined` verdict. Verdicts may name
  only `HostFacts.UpstreamFindingIDs` (`Command.Facts`), which the host
  sets (nil refuses every verdict). `LaneFindings(chain) (kept []Finding, dismissed
  []DismissedFinding)` applies them along a lane: dismissed findings move to
  `dismissed` with the reason and the dismissing run; refined ones are
  replaced; findings are deduped by fingerprint. A new finding whose id is
  taken in the lane, was dropped by its own run, or exceeds
  `MaxFindingIDBytes` is renamed `<run id>/<id>` (a `lane-<hash>` id when
  that would exceed the bound). A lane parent's input handoff in
  `ContextFor` shows the lane's findings without its own verdicts.
- `Finding.Fingerprint` (`FindingFingerprint`: severity, location and
  wording; always computed on submission, a submitted value is
  overwritten) and `Finding.Supersedes`.
- Capability `read_step_result` (`ReadStepResultTool`) for every run runner
  (`CapabilitiesFor` answer/code/findings and `CapabilitiesForDocPage`),
  with `ReadStepResultInput` (`step` or `run_id`, optional `part`) and
  `ReadStepResultSchema`. It is an essential skill tool: `allowed-tools`
  narrowing keeps it for runs (it is never added where the base lacks it).
- `testdata/compat/flow_context.json`.
- Flow groups (`flow.NodeGroup`): a block whose agent steps (members, its
  `body`) run at the same time in lanes and join into one result. Group
  settings `Node.Group` (`activity.GroupPolicy{max_parallel, rerun}`;
  `max_parallel` 1..members, 0 = every member; `rerun` is `all` only).
  Members carry `optional`, `after` (the member of the same group they
  follow) and `when` (`activity.When{kind: done|found|clean|always,
  severity}`, nil = done). Validation: 1..`Limits.MaxGroupMembers` agent
  members, each in one group and in no loop of its own; at least one
  required member; at most one code member and one local member; a findings
  member next to a code member runs after it in its lane; lanes are acyclic
  chains inside the group; `when` only on a member that follows another,
  `found` (with a severity) and `clean` only after a findings member;
  members have no edges, no triggers and are never the start. A group is
  one loop body entry (it may be the entry; the back edge then targets
  the group), cannot hold groups or loops, and collapses like a loop in
  the cycle check. Group outcomes: `done`, `failed` and `changes_requested`
  when a findings member or a code member requiring acceptance can send it
  back.
- `Node.Context` (`activity.ContextSettings`, agent steps only).
- Required blocks are locked like required steps: a required loop or group
  from the inherited flow (`Options.Parent`) keeps its body (same steps,
  same order), a required group keeps its settings, and each of its
  members keeps its type, skill, `after`, `when` and `optional`.
- `flow.Graph.GroupOf`, `flow.Resolved.Lead` (the code member when it
  heads a lane, else the first lane head in body order: a lane head always
  runs, so the join run always has a run to take its place from; the
  group's revision still comes from the code member wherever it sits).
  A group resolves to its lead's runner. `Graph.LoopOf` of a
  member returns its group's loop; `Resolved.FirstOf` skips members.
- `activity.FlowHop.Group` (`GroupHop{members []MemberHop, lead, policy}`;
  `MemberHop` = the member's `FlowHop` plus `after`, `when`, `optional`):
  `Resolved.Hop` into a group, directly or as a loop's first entry, names
  the group (runner = lead's) and pins its members.
- `activity.FlowRef.Group` (`GroupRef{node, name, id, members, lead,
  policy, exits}`) on every member's ref; `id` is the id of the run that
  entered the group (kept by later lane members, retries and
  refinements). Members pin no hops of their own; `exits` are the group's
  outcome hops, which its join run follows. `FlowRef.IsMember`,
  `FlowRef.IsJoin`. Members carry
  their group's loop state; a lane head of a group that is its loop's first
  entry starts the next round. `FlowRef.MapHops` also maps member hops
  and exits.
  Non-group flows keep their JSON and digests (every new field is
  omitted when empty); `testdata/compat/flow_groups.json`.
- Group runtime (`activity/group_runtime.go`): `GroupStateOf(entered,
  runs, ref GroupRef) GroupState`, pure. `entered` is the run that entered
  the group (its id is `GroupRef.ID`; `GroupState.Ref` is the pinned group
  with that id), `runs` any runs of the subject (those of the execution
  count: a member's latest attempt is its current one, the latest join run
  not cancelled is `Joined`). `GroupExecution(runs, id)` finds an
  execution among a subject's runs (entering run, members oldest first,
  the group a member pinned). `CheckGroup(runs, actor, run, type, facts)`
  is `GroupState.Check` of the run's execution (nil outside one): hosts
  call it under their lock for every command on a run.
  `GroupState.Stalled(facts)` (the host's `GroupStalled` while members are
  ready, neither joined nor stopped) is the one stall rule for
  `ResumeGroup` and views; `GroupState.Lanes()` and `MemberResult(member)`
  render a group; `GroupState.Basis()` digests its member runs at their
  versions. Lanes: heads start at once;
  a follower waits for the member it follows to finish (skipped counts as
  finished), then starts when its `when` holds (`always` in any case, a
  skipped parent included; `found`/`clean` read the lane's final findings,
  `LaneFindings`), else it is skipped; a skip or a failure skips the rest
  of the lane up to the next `always`. `Policy.MaxParallel` bounds ready
  plus working members. Optional members never fail or block the group. A
  code member has no failed-check round of its own inside a group: a
  failed required check fails the member (pending checks keep it working).
  Every member's state (`MemberState`: its runs and current attempt,
  `LaneHead`, `Ready`/`Waiting` (no free `MaxParallel` slot), `Skipped`
  with a `SkipReason` (`condition`, `lane_failed`, `after_skipped`),
  `Finished`, `Outcome`, `Cost`), `Complete`, `StoppedBy`,
  `GroupState.Ready()`, `Predecessor(node)` (the run a member starts
  after), `Currents()`, `Open()`. `GroupHop.Lane(node)` is the one walk
  along a lane (`LaneHead`), bounded on a pinned hop that closes a cycle.
  `Run.Finished()` and `FinishedStates` (submitted or terminal). A
  member's cost never goes below zero.
- The join run: `NewJoin(id, state, previous)` creates a complete
  execution's join run, a submitted run on the group node following the
  entering run (`PredecessorID`), with `GroupHop.JoinRunner` (findings
  when a member reviews, else code when one changes code, else answer),
  named after the group (`SkillName`), no capabilities, and the lead's
  owner, subject, inputs, location, step mode, policy and loop state. Its
  `Hops` are the group's exits; its `Findings` the union of every lane's
  final findings (deduped by fingerprint, colliding ids renamed, each with
  `Finding.Sources`; `Finding.Advisory` when no required lane holds it:
  an advisory finding never blocks); its `Outputs` the revision (the code
  member's, else the entering run's) with its `Checks`; its `Cost` the
  entering run's plus every attempt's spend; `Run.Join` (`join`:
  `Join{outcome, members, dismissed, answers}`) the rest: outcome `failed`
  when a required member failed or was skipped after a failure,
  `changes_requested` when a required lane's final findings hold one at or
  above the loop's bar or a required non-findings member was sent back,
  else `done` (a lane is a path from a lane head to a member nobody
  follows, required when a required member on it ran, every member's
  verdicts applied, an optional follower's dismissals included);
  `GroupMember{node, runner, run_id, outcome, skipped, optional, cost}`;
  lane dismissals (`DismissedFinding`; a finding another lane kept is only
  kept); one `Handoff` per answer member. `Outcome()` of a join run is
  its group's. `previous` carries people's notes over to a replacement;
  `GroupState.Rejoin(join)` says when a host replaces it: a member run's
  version moved since it joined (`Join.Basis`, `basis`) and nobody decided
  on it.
- Group placement: `GroupState.MemberSuccessor(member)` places a ready
  member after the run it follows (its pinned location else the
  predecessor's, the entry's step mode, a lane head's feedback);
  `PlaceMembers(runs, requests)` keeps at most one member of an execution
  on the developer's machine (a later local member request moves to the
  cloud and starts at once; a retry of the local member stays; a failed or
  cancelled one frees it). Hosts apply it under their lock before
  `NewRun`.
- `SuccessorRun.Node` (the node the follow-up is placed on; the
  execution a member joins is pinned by `flow.Resolved.RefVia` alone) and
  `SuccessorRun.Start` → `Request.Start` (`json:"-"`): the follow-up starts
  `ready` (an automatic hop, or a member of a group placed in the cloud,
  whoever started it; a local member waits for its developer).
- `testdata/compat/group_runtime.json`.
- `HostFacts.GroupStalled`; `HostFacts.UpstreamFindingIDs` (the findings
  a submission was handed; host facts no longer sit on `Command`).
- `flow.Issue.Code` (`code`, `IssueCode`): the group rules name themselves
  (`group_size`, `group_policy`, `group_member_kind`, `group_member_twice`,
  `group_required`, `group_code`, `group_local`, `group_lane_cycle`,
  `group_review_order`, `group_after_self`, `group_after_unknown`,
  `group_when_without_after`, `group_when_severity`,
  `group_when_not_review`, `group_outside`, `group_triggers`,
  `group_and_loop`) so clients word them; other issues carry none.

### Changed (breaking)

- Stop conditions (`loop`) on a node that is not a loop are reported on
  field `loop` ("only loops have stop conditions"), no longer `body`.
- A narrower scope can no longer change the body of a required loop (it
  could before: only type and skill were locked).
- The command constant `activity.Handoff` is renamed `activity.HandoffRun`
  (the name now belongs to the step handoff type); its wire value stays
  `handoff`.
- Submitted findings carry `fingerprint`, so evidence digests of new
  findings submissions differ from 0.7.0 (stored runs keep their digests).
  `EvidenceDigest` covers `Run.Verdicts` when present (unchanged without).
  `capabilities.json`, `doc_page.json`, `dismiss_finding.json` and
  `resolve_finding.json` change accordingly.
- `Run.Successor` returns `[]SuccessorRun`: a hop into a group starts one
  follow-up per lane head ready at entry (body order, bounded by
  `max_parallel`), each with its member's `Node`; every other command
  returns exactly one. A hop that starts no step is refused
  (`ErrValidation`) instead of returning a follow-up without a runner. A location choice on `Next` into a
  group is refused (`ErrValidation`; `CanChooseLocation` is false there):
  members run where their hops are pinned. `Run.SuccessorNode(Next)` names
  the group node for a hop into a group; hosts place members from
  `SuccessorRun.Node`.
- Group members follow no hop of their own: `FlowNext`, `AutoHop`,
  `NextRunner` and `ApplyFixes` give nothing for a member (a code member
  with failed checks no longer repeats itself). The group's join run
  follows its outcome like any run: the loop's stops read its cost, its
  findings and (with a code member) its revision, `LoopStepOf` and
  `RefVia` read it like any step, it may apply fixes whatever its runner,
  and its `OpenDecisions` are its own findings (answered on it). `AutoHop`
  into a group needs every ready lane head pinned to the cloud.
- `EvidenceDigest` of a join run also covers its group record (outcome,
  lane dismissals without people's notes, members' runs and outcomes);
  every other digest is unchanged.
- `FollowedBy(runs, run)`: an open run follows it by `predecessor_id`
  (the host's superseded fence).
- `NewRun` starts a follow-up `ready` only on `Request.Start`
  (`SuccessorRun.Start`); a `PurposeFlow` actor alone no longer does.
  Hosts pass the placement's `Start` on.
- `flow.Resolved.RefVia` pins a member's execution in one rule: after a
  member of the same group, that member's execution; after any other run
  (a lane head, a later member whose lane never ran, the group's join run
  entering it again), that run's id.
- `LoopPolicy` treats an advisory finding as not blocking; a submission
  never carries `sources` or `advisory`.
- `flow`'s validation helpers take one issue adder with an optional code.
  `Limits` and the issue codes live in `flow/limits.go` and
  `flow/issues.go` (no API change).
- The default flow size limit rises from 16 to 40 nodes (`flow.MaxNodes` is
  now 40 and equals `DefaultLimits.MaxNodes`). `MaxLoopBody` and
  `MaxLoopIterations` keep their values (4, 6) and stay exported as the
  defaults; validation no longer reads them directly.

## 0.7.0

Additive, no API changes. Release order: service first, then the CLI. The
CLI is unaffected: it reads runner capabilities only, which do not change.

### Added

- `CapabilitiesFor("", scope)` (the person's own Zoe chat) adds
  `find_doc_passages` (passages of the published pages the person reads,
  anywhere in the organization), beside `docs_map` and `find_doc_claims`.
  Runs and follow-ups never get it. `capabilities.json` gains the name in
  the conversation lists.

## 0.6.0

Release order: service first, then the CLI. Older CLIs keep working: they
ignore `resolution` on a finding and the `resolve_finding` command, and the
CLI uses none of the changed Go APIs (it builds against this version
unchanged; `StartsFrom` is not used there).

### Changed (breaking)

- Docs pages are opt-in for skills: `skill.Manifest.StartsFrom` without
  `steermi-starts-from` returns `Result.Subjects` without `doc_page` (a
  skill written for work items or sessions read oddly on a page). Built-in Plan and Review stop starting
  from docs pages: their `starts_from` in `skills_flows.json` loses
  `doc_page`. Docs reconcile and Docs fix declare `doc_page`. Custom docs
  skills add `steermi-starts-from: doc_page`. Flow steps are not limited by
  it: a docs page flow may still place Plan (or any answer/findings skill)
  on a page, and pinned `system:doc:1` runs keep their Plan step
  (`flow.Graph.Resolve` checks only the result).
- `MaxDismissalReasonRunes` is renamed `MaxFindingNoteRunes` (600): it
  bounds every person's note on a finding, a dismissal reason and an
  answer's text.
- One lock rule for notes on findings: `dismiss_finding` and
  `resolve_finding` are accepted only while the findings run is submitted
  and nobody decided on it (no `Decision`, no `StepDecision`). Before, a
  dismissal was also accepted on a completed run and after decisions.
  Dismissals and answers both change what a fix applies, so they lock
  together when the run hands off (completes) or is decided on: a fix and
  an approval always cover the notes they saw.
- Open questions block every command that locks the notes: while a
  findings run has a decide finding nobody answered or dismissed
  (`Run.OpenDecisions` > 0), `Next`, `ApplyFixes`, `Decide` of any kind,
  `approve_step` and `request_step_changes` are refused (`ErrConflict`,
  and left out of `AllowedCommands`), and `Run.AutoHop` has no hop, so the
  flow advancer waits; once every question is answered or dismissed a
  person decides or starts the hop. So no command can lock a question
  unanswered (a decision before the answers used to leave the run stuck:
  locked notes, hand-off refused). `cancel` is unchanged (a current
  submission is still not withdrawn).
- Dismissing an answered decide finding drops its answer: a finding is
  answered or dismissed, never both.
- A findings run that asked a person anything (any `decide` finding as
  submitted, answered or dismissed since) never follows an auto edge:
  `Run.AutoHop` has no hop for it, before or after the answers, so the
  flow advancer never starts its next step; a person starts it with
  `next` once every question is answered or dismissed. A decision at an
  approval node (`approve_step`, `request_step_changes`) is still an
  explicit start of the hop it chose. AutoHop reads only the findings as
  submitted, so answering or dismissing never makes a hop automatic.
  Hosts that relied on the last answer starting an auto hop show `next`
  to a person instead.
- Finding shapes, as data (`actionTargets`, `patchActions`,
  `quotedActions` in `finding.go`): `SubmitFindings` drops a
  `markdown_patch` on any action other than `update_target`,
  `update_subject` and `merge_into_target` (like submitted notes, it is
  cleared, not refused), and refuses a `decide` finding without a
  `doc_page` or `context_entry` target or without both `subject_quote`
  and `target_quote` (the Docs reconcile skill already promised this), and
  a `decide` finding on a docs page run whose `doc_page` target is the
  run's own page.
- `Run.BindCandidate(candidate, digest, inputs) error` now returns an
  error: it shares one pin step with `RepinSources`, which refuses an
  empty digest or a ref that `OutputRef.Validate` rejects
  (`ErrValidation`), leaving the run unchanged.

### Added

- Decide findings (testdata `resolve_finding.json`, new): suggestion action
  `decide` (`activity.SuggestDecide`, a target action) asks a person which
  side of a contradiction is right. `Finding.Resolution`
  (`activity.FindingResolution`: `choice` subject/target/other, `text`,
  `by`, `at`) holds the answer; `activity.ResolveFinding`
  (`resolve_finding`, public; `Command.Choice`, `Command.Reason` as the
  text) records it, owner or manager as a person, under the lock rule
  above; answering again replaces the answer; a dismissed finding cannot
  be answered. Resolutions are not evidence: the evidence digest and
  fingerprints ignore them, and `SubmitFindings` clears a submitted
  resolution. `Run.OpenDecisions` counts unanswered decisions.
  `ResolutionChoice.Valid()` checks one.
- What a fix applies, in the contract (hosts no longer compute it):
  `Run.FindingsFor(page string) []Finding` (the kept findings, not
  dismissed and decide findings only when answered, that the fix on `page`
  applies) and `Run.LinkedFixPages() []string` (the other
  pages a docs page check's kept findings ask to change, once each, in
  finding order). On a docs page check of page S: `update_subject` → S;
  `update_target` / `merge_into_target` on another page T → T; an answer
  → the side it says is wrong (subject right → T, target right → S,
  neither → both S and T, the only finding two fixes apply); a decision on
  an AI rule and every finding that edits no page (follow-ups) → S. Any
  other run's subject gets every kept finding. The `resolve_finding.json`
  golden records `findings_for_subject` and `linked_fix_pages`.
- `Run.LinkedFromID` / `Request.LinkedFromID` (`linked_from_id`, ≤ the new
  `MaxRunIDBytes` = 128): a docs page run that applies findings of a run on
  another page (a check of page A found page B wrong). A reference, not a
  parent: only docs page runs, never the run itself. Retry and Refine keep
  it (`SuccessorRun.LinkedFromID`, new; the same fix again), Next and
  ApplyFixes drop it; a successor may only carry its parent's link.
  `resolve_finding.json` records a linked fix (`linked_fix`) and its Retry
  successor (`linked_fix_retry`), and its check gains an `update_target`
  finding on page-2 (`findings_for_page_2`, `linked_fix_pages`).
- `Command.Reason` is documented as the person's free text for every
  command (a dismissal reason, an answer's text, feedback, a decision's
  reason); no wire change.
- `Run.RepinSources(digest, inputs) error`: replaces the pinned inputs of a
  suggested docs page run with no predecessor before it is confirmed
  (findings outputs follow). The inputs must still pin the subject page and
  each ref must validate (`ErrValidation`); another run or state is
  `ErrConflict`. Hosts re-read a docs check's related pages as the person
  who confirms it.
- `Run.AwaitsStart()` (suggested, or waiting with `execution_busy`),
  `Run.AcceptsFollowUp()` (submitted, completed, failed or cancelled; a
  waiting run resumes in its session) and `Actor.Human()` (the existing
  "a person, not a viewer, no machine purpose" rule, now exported).
- `CapabilitiesFor("", scope)` (the person's own Zoe chat) adds `docs_map`
  and `find_doc_claims` (the Docs map: page digests and claims of every
  page the person reads). Runs never get them: a run sees its pinned
  sources only.
- `CapabilitiesForFollowUp(subject, scope)`: the read-only tools of a
  person's follow-up question in a stopped run's session: `get_doc_page`
  only for a docs page run, which hosts limit to the run's own page and its
  pinned sources (the answer lands in the run's shared session, so it reads
  only what the run read: no listings, search or Docs map); work, docs and repository reads
  for any other; intersected with `CapabilitiesFor("", scope)`. No write,
  submit, command, skill, MCP or web tool. `capabilities.json` gains
  `follow_up` per subject and scope (and the two Docs map tools under
  `conversation` only).
- Built-in skills 0.11.0 (`doc_page_v2.json` and `skills_flows.json`
  change by the built-in version and the two docs skill digests;
  `skills_flows.json` also by Plan's and Review's `starts_from`, above):
  Docs reconcile asks with `decide` instead of guessing, is told which
  finding shapes are refused (and that a stray patch is dropped), and writes its summary for the page owner.
  Docs fix applies the findings its host hands it for its page
  (`Run.FindingsFor`), reads which side the page is from the finding's
  `target` and the answer from `resolution` only (no host-only fields),
  and fixes a page whose check ran on another page.

## 0.5.0

Release order: service first, then the CLI. The CLI does not evaluate page
triggers; it only needs the bump to build against 0.5.0.

### Changed (breaking)

- Docs page triggers are off or ask (`flow.PageTriggerModes`, new): a page
  trigger run has no automation owner, so it is always left suggested.
  `Resolved.Validate` refuses `auto` on a page trigger ("page triggers are
  off or ask"); board triggers and edges keep off/ask/auto.
- `activity.EvaluatePageTrigger(t, event) bool`: the `location` and `owner`
  parameters and the returned state are gone (a fired page trigger is always
  suggested). `auto` no longer fires.
- `testdata/compat/doc_page.json`: the triggered flow's `check` page trigger
  is `ask` (was `auto`), so its digest changes. Hosts rewrite stored docs page
  graphs with `auto` page triggers to `ask` before upgrading.

## 0.4.0

Release order: service first, then the CLI. The CLI must bump with this
release: a CLI on 0.3.1 or older does not know `review_inconclusive` or the
new stall rules, so `steermi done` mis-renders inconclusive and stalled
loops (and a decided approval) of runs the service placed with 0.4.0.
Older CLIs keep working otherwise: they read `approval` on a hop and ignore
the new fields.

### Added

- Approval nodes that decide (testdata `approval.json`, new):
  - `flow`: an approval node may have `approved` and `changes_requested`
    edges (each at most once; none = the plain hand-off as before) and
    `approver` (`flow.Node.Approver`, `activity.Approver`: `owner` default,
    stored as absent | `team_managers` | `reviewers`; `Valid`, `OrDefault`).
    `Resolved.Outcomes` lists them; validation lets only edges leaving an
    approval close a cycle outside a loop and refuses a decision that leads
    back to an approval without a step. Back into a loop goes through the
    loop node; `RefVia(…, next)` counts that re-entry as a round (`retry` and
    `refine` never do). Docs page approval nodes are decided by the run's
    owner only (`team_managers` / `reviewers` refused).
  - `activity.FlowHop`: `stop_name`, `approver` and `decide` (the pinned hop
    of each decision, nested) on hops that end at an approval node.
  - Commands `approve_step` / `request_step_changes` (`ApproveStep`,
    `RequestStepChanges`; public, in `AllowedCommands`, not spawning;
    `CommandType.IsStepDecision`), recorded as `Run.StepDecisions`
    (`StepDecision`: `node`, `outcome`, `user_id`, `reason`,
    `evidence_digest`, `at`). Admitted while the run waits at the node
    (below) for the node's approver (`owner` = the run's owner;
    `team_managers` = `HostFacts.TeamManager`; `reviewers` = a listed
    `Policy.ReviewerIDs` member, else `HostFacts.ProjectWriter` other than
    the owner) or an organization owner or admin, as a person: forbidden,
    then stale (a blocker), then conflict (not waiting, no edge for the
    decision, fenced). One decision per stop; a reason (≤
    `MaxFeedbackRunes`) is required for `request_step_changes`.
  - `HostFacts` (`TeamManager`, `ProjectWriter`, `Fence`): what the host
    knows about one run (and the person acting on it) for one call, passed
    as `Command.Facts` (`Apply`, `Successor`) and to
    `AllowedCommands(actor, facts)`. Only step decisions read them; the
    zero value admits only the owner, listed reviewers and organization
    owners/admins. `DecisionFence` (`Superseded`, `Moved`, `Unknown`;
    `Fences`): a decision that could never take effect is refused
    (`ErrConflict`; `Unknown` → `ErrSourceUnavailable`) and the run does not
    wait.
  - `Run.Approval(fence)` (`ApprovalStop`: the node the run waits at
    undecided, else the one the latest decision was made at; `Waiting` is
    the one "waits for a decision" rule: submitted or completed, no blocker,
    undecided, not fenced). `Run.FlowStages` (`FlowStage`: the outcome's
    hop, then the hop each decision chose, so hosts apply each stage's
    statuses once; the last stage's `Decision` says a person chose the hop
    `FlowNext` returns).
  - `Run.FlowNext` walks the decisions made on the run's current evidence
    and returns the hop the latest one chose, with no stop. `Run.AutoHop`
    holds for a decided hop into a cloud step without an auto edge (the
    decision is the start; step mode `ask` and local hops still wait).
  - `Feedback` (`text`, `source`, `by`) with `FeedbackSource`
    (`FeedbackRefine` `refine` | `FeedbackStepDecision` `step_decision`;
    `Valid`): a Refine reason, or the reason of the "changes requested"
    decision that chose the hop `Next` follows, with who asked. Carried as
    `SuccessorRun.Feedback` → `Request.Feedback` → `Run.Feedback` (one
    `*Feedback`, nil without one; every source stored explicitly). The text
    is a person's: hosts give it to the model as data.
- `Run.ContradictsApprove(cmd)`: a findings submission recommending
  `approve` with a finding at or above `BlockingSeverity` (what `Apply`
  refuses), so runners can check first.
- `flow.Node.Note` (approval nodes, ≤ `flow.MaxNoteLength` = 500
  characters, stored trimmed) carried as `activity.FlowHop.Note`. Display
  only.
- `activity.FlowRef.MapHops(func(FlowHop) FlowHop) FlowRef`: a copy of the
  ref with every pinned hop mapped: each outcome's, the loop's exhausted hop
  and the decision hops nested under either. Hosts resolve pinned hop
  locations with it instead of walking the hop tree.
- `activity.BlockerReviewInconclusive` (`review_inconclusive`), a loop stop
  reason.
- `activity.LoopPolicy.Blocking()` (the severity from which a finding
  blocks: `stop_below`, `high` when unset), `LoopPolicy.StallFingerprint`
  (a round's open blocking findings by `stall_match`, `""` when none) and
  `Run.BlockingSeverity()`.
- `flow.VersionV2` (`system:2`), resolvable through `flow.BuiltinGraph`.

### Changed

- Default flow `system:3` (`flow.DefaultVersion`, `flow.Default()`): Review
  has a `failed` edge to the hand-off node, the loop is named "Build and
  review", the approval node "Needs a decision", and the loop states
  `stall_match: location` (`stall_rounds` stays 2, `stop_below` stays
  `high`). `system:2` keeps its graph and digest. `testdata/compat`:
  `skills_flows.json`, `doc_page.json` (`work_item_default_digest`),
  `flow_attribution.json` and `flow_run_ux.json` follow `system:3`; hand-off
  hops there and in `loop_ledger.json` gain `stop_name`.
- One "does this finding block" rule (`LoopPolicy.Blocking`): a finding
  blocks at or above the loop's `stop_below`; an empty `stop_below` (and a
  run outside a loop) means `high`. It decides a loop review's `approved`
  outcome, stall fingerprints, the loop ledger's reds and the refused
  `approve`. Behavior change for loops pinned without `stop_below` (no
  built-in flow has one): a review whose findings are all below `high` is
  now `approved` (was `changes_requested`), and medium/low findings no
  longer count for stalls or ledger reds there.
- `findings` (`SubmitFindings`) refuses, with `ErrValidation` and a message
  naming the severity, an `approve` that carries a blocking finding.
- `Run.Outcome` of a findings run: only recommendation `approve` is
  `approved`. `inconclusive` is `exhausted` inside a loop, which `FlowNext`
  sends to the loop's exhausted hop with stop `review_inconclusive` (no
  edge of the step is needed), and `failed` outside a loop. A reviewer's
  `request_changes` decision on the current evidence still wins, inside a
  loop too (the changes-requested hop, no stop). `LoopState.Stop` no longer
  reports `review_inconclusive` itself and is asked only for a pinned hop.
- Loop stall detection (`LoopState.Stop`, `flow.Resolved.RefVia`): only
  blocking findings count, and a finished round is recorded without the
  findings a person dismissed before the next round started; a stall needs
  the same fingerprint in the last `stall_rounds` consecutive rounds
  (`LoopState.Fingerprints` holds one entry per round, `""` when nothing
  comparable); `stall_rounds` is 0 (off) or 2..6 and governs findings only;
  a failed-check round failing the same checks as the round right before it
  always stops (was: repeated `stall_rounds` times); an absent
  `stall_match` means `location` (was `exact`, `FingerprintBy(…, "")`
  follows).
- `apply_fixes` is refused (`ErrConflict`) once the run's flow stands at,
  or passed, an approval node that decides: "one more round" there is
  `request_step_changes`, recorded with its reason. It is not offered
  beside `next` after a decision. A plain hand-off keeps it.
- `flow.Resolved.Outcomes`: a code agent step has `changes_requested` only
  while it requires human acceptance (`requires.acceptance`); `Validate`
  refuses such an edge otherwise and `Ref` pins no hop for it.
- Approval logic moved to `activity/approval.go`, the guard table to
  `activity/guard.go`, built-in flows to `flow/builtin.go` (no API change).

### Changed

- `Run.Feedback` (and `Request.Feedback`) is a `*Feedback` object
  (`{"text", "source", "by"}`) instead of a string. Stored runs with a
  string `feedback` (always a refine) must be rewritten by the host.

### Removed

- The flow simulator: `flow.Resolved.Simulate`, `Script` (and
  `Script.Valid`), `ValidScripted`, `SimResult`, `SimStep`, `SimEnd`,
  `SimApproval`, `SimOpen`, `SimLimit`, `SameAsBefore`, `CheckFailed`,
  `MaxScriptedVisits`, `MaxSimulatedSteps`. No host simulates flows any
  more.
- `flow.WorstCaseCost`: rounds × a per-run budget was never a real bound.

## 0.3.1

- Go 1.27.4 (`go` directive). No API change.

## 0.3.0

### Added

- Flow run UX (testdata `flow_run_ux.json`, new):
  - `activity.Run.BlockerDetail` (`blocker_detail`, `BlockerDetail`:
    `repository_unreachable`, `access_lost`, `inputs_moved`): a
    safe cause code beside `Blocker`, set by the host through the internal
    `Command.BlockerDetail` on `Interrupt` and cleared by any other command
    that changes the blocker. Each detail explains only its blockers
    (`BlockerDetail.Explains`: `repository_unreachable` / `access_lost` →
    `source_unavailable`, `inputs_moved` → `inputs_changed`; an unknown
    detail explains nothing); `Interrupt` refuses any other pairing with
    `ErrValidation`. Budget blockers name their cause already and carry no
    detail.
  - `activity.LoopPolicy.Advance` (`advance`, `LoopAdvance`: `auto` | `ask`,
    missing = `ask`; an explicit `ask` is normalized to empty) and
    `LoopPolicy.AutoAdvance`: every hop between steps of
    the same loop (and its failed-check rounds) is automatic exactly when the
    loop advances by itself.
  - Agent node `location` (`activity.LocationRule`: `RuleInherit`
    `inherit` | `RuleCloud` `cloud` | `RuleLocal` `local`, missing =
    `inherit`; `Valid`, `Fixed`), validated (agent steps
    only; docs page steps never `local`). `activity.FlowHop.Rule`
    (`location_rule`) carries the target step's rule; `FlowHop.Location`
    (`location`, `cloud` | `local`) is filled by the host when it places a
    run. `FlowHop.InLoop` (`in_loop`) is pinned on hops between steps of the
    same loop (and the failed-check round): the loop's `advance` decided
    `Auto` and the loop's stops bound it, so hosts gate only hops without
    it on their auto-edge policy (hops pinned before read false).
  - `activity.Run.StepMode` / `Request.StepMode` (`step_mode`, `StepMode`:
    `flow` | `ask`, missing = `flow`): "pause after each step". One
    representation: empty and `flow` both mean flow, a run stores flow as
    `""` (stored runs without the field read flow) and ask as `ask`.
    `NewRun` validates the request's mode and takes it as given (empty =
    flow, never the parent's); a successor gets the chain's mode through
    `SuccessorRun.StepMode`. `StepMode.OrDefault` is the effective mode
    hosts show.
  - Command `set_step_mode` (`SetStepMode`, public, in `AllowedCommands`):
    owner or manager as a person, on a run placed on a flow that can still
    continue (not terminal, no final blocker, and once submitted only while
    it has a next step); `Command.StepMode` (`step_mode`) is required there
    and optional on `confirm` and `next`, where the same rule applies (a
    person, a run whose flow can continue; else `ErrForbidden` /
    `ErrConflict`, so a `confirm` with a mode on a run off a flow is
    refused). The guard table admits every
    command with its choices (location, step mode) in one place, so
    `AllowedCommands`, `Apply`, `Successor` and `CanChooseLocation` agree.
  - `Command.Location` (`location`): optional on `confirm` of a suggestion
    (it runs there; a waiting run moves with `take_local` / `resume_cloud`)
    and on `next` (the successor runs there). Owner only, as a person; docs
    page runs stay cloud.
  - `Run.Successor(Actor, Command) (SuccessorRun, error)` (was `(Runner,
    error)`): one pass returns the follow-up's `Runner`, its `Location`
    (the person's `next` location with `LocationChosen`, else the pinned
    hop's location, else the run's own) and its `StepMode` (the person's
    `next` choice, else the chain's, stored as a run stores it). Hosts
    request successors with all of it, and `NewRun` takes the placement as
    given.
  - `Run.CanChooseLocation(Actor)`: whether the person may pick where the
    next start runs (a suggestion's `confirm`, else `next`, with a
    location), asked of the guard table; hosts no longer probe commands.
  - `activity.Rule.Matches(Transition)`: whether a board rule fires on a
    transition wherever its run would execute; `EvaluateRule` is built on
    it (unchanged results). Hosts skip non-matching rules before resolving
    a location.
  - `activity.AdvancePausedReason` (`owner_inactive`, `project_moved`,
    `auto_not_allowed`, `no_provider_key`, `route_not_allowed`; `Valid`):
    why a host did not start a hop `AutoHop` admitted.
  - `OutputRef.Normalize` and `OutputRefError` (wraps `ErrValidation`,
    names the field): `kind` must be a known ref kind; a repository output's
    `resource_id` and `repository_id` fill each other and its `commit_sha`
    must be a full SHA (40 or 64 hex, lower-cased); other outputs need
    `resource_id`. `Normalize` fills fields and then runs the same check of
    what a ref names that `Validate` runs (`Validate` adds the host-resolved
    revision and hash). Agents' tools, the
    CLI and the host normalize submissions with it instead of their own
    copies.
  - `flow.VersionV1` (`system:1`), resolvable through `BuiltinGraph` for
    pinned runs; its digest is unchanged and its hops are unchanged except
    the new `in_loop` marker on build → review and review → build; `Auto`
    stays false on every hop (`TestSystemV1HopsUnchangedExceptInLoop` pins
    the v0.2.0 hop literal).

- `flow.Script.Valid`, `flow.ValidScripted` and `flow.MaxScriptedVisits`:
  the simulator's script vocabulary (edge outcomes, `SameAsBefore`,
  `CheckFailed`) and bounds, so hosts validate scripts without restating the
  list.
- `activity`: docs page subject `SubjectDocPage` (`doc_page`). A docs page
  run is an ordinary run (not a session workflow) with no project or work
  item: scope = the page's docs area (`organization` with the organization id
  as `ScopeID`, `workspace`, `team` or `project`), runner `answer` or
  `findings`, cloud only. Flow successors (parent runs) stay on the parent's
  page; work item and page chains never mix. `TakeLocal` and
  `Handoff` are forbidden on it; `ResumeCloud` still resumes a blocked run in
  the cloud. `Run.IsDocPage`.
- `activity.CapabilitiesForDocPage`: the allowlist of docs page runs
  (`capabilities.json` gains a `doc_page` entry; existing entries unchanged):
  read the page and its area, web research, questions, todo list, skill
  files and instruction conflicts; answer adds `update_doc_page` (hosts admit
  only the subject page) and `submit_activity_outputs`, findings adds
  `submit_review_findings`. No work item, sprint, cycle or comment tools.
- `activity.Finding`: optional `target` (`FindingTarget`: `doc_page`,
  `context_entry` or `project_brief`, id, version), `subject_quote` and
  `target_quote` (each at most 400 characters; target id and version at most
  128 bytes each) and `suggestion`
  (`FindingSuggestion`: action `link_related`, `mark_superseded`,
  `update_target`, `update_subject`, `merge_into_target`, `update_rule`,
  `retire_rule` or `none`, a markdown patch of at most 8 KB and a rationale
  of at most 600 characters). `SubmitFindings` validates them when present:
  target actions need a target, rule actions a `context_entry` target, a
  target quote a target. All fields are omitted when empty, so existing
  findings, evidence digests and loop fingerprints are unchanged.
- `activity.PageTrigger` (`published` | `updated`, mode off/ask/auto) and
  `EvaluatePageTrigger`.
- `skill.SubjectDocPage`: answer and findings skills can start from a docs
  page (`Result.Subjects`); code skills cannot. A skill limits it with
  `steermi-starts-from` as before.
- `flow.Graph.Subject` (`work_item` when empty, `doc_page`) and
  `flow.Node.PageTriggers`. Docs page flows refuse status nodes, status
  triggers and code steps (`Resolve` reports code skills in them); work item
  flows refuse page triggers and leave the subject empty (an explicit
  `work_item` is refused, so each flow has one digest); an inherited flow
  must have the same subject; `Rules` is empty for docs page flows. `Resolved.PageRules`, `Graph.SubjectKind`,
  `flow.DefaultFor` / `DefaultVersionFor` (work items: `Default`, `system:1`,
  unchanged; docs pages: one Plan step then End, `system:doc:1`).
- `skill/builtin` 0.10.0: `steermi:docs-reconcile` (findings, starts from
  `doc_page`, effort medium: compare the subject page with the pinned related
  pages, report contradictions, duplicates, superseded content and stale
  facts with verbatim quotes, a target per cross-page finding and a
  `suggestion.action`; read-only) and `steermi:docs-fix` (answer, starts from
  `doc_page`: apply the kept findings to the subject page with one
  `update_doc_page` (the host sends the version read as the expected
  version); a refused write, or nothing to apply, still submits the
  unchanged page; other pages become follow-ups).
  Neither is `Required`; `Runners` still lists each runner once and
  `ID`/`For`/`Ref` still return Plan, Build and Review. `RunnerOf` also
  answers for the docs skills (they are flow steps).
- `skill/builtin` 0.10.1: `steermi:docs-reconcile` states the direction of
  `mark_superseded`: the subject page replaces the target; when the target
  replaces the subject the finding still uses `mark_superseded` with a
  rationale starting "Reverse:". Only that skill's digest changes
  (`skills_flows.json`, `doc_page_v2.json`).
- `skill/builtin` 0.10.2: `steermi:docs-reconcile` requires a
  `subject_quote` on every finding and a `target_quote` on a finding with a
  `doc_page` target (hosts drop findings without them). Only that skill's
  digest changes (`skills_flows.json`, `doc_page_v2.json`).
- `skill/builtin` 0.10.3: `steermi:docs-reconcile` and `steermi:docs-fix`
  write the text people read (finding `description`, `suggestion.rationale`,
  summaries, `change_summary`) in plain language ("edit the other page",
  "mark one page as superseded") and never name actions, tools, commands or
  field names there. Only those two skills' digests change
  (`skills_flows.json`, `doc_page_v2.json`).
- `skill/builtin` 0.10.4: `steermi:build` writes branches, commits and merge
  requests in its build report and comments as markdown links built from the
  `web_url` its git tools return, never an invented URL (`SKILL.md`,
  `build-report-template.md`; merge requests linked as !N or #N, never `<!N>`). Only that skill's digest changes
  (`skills_flows.json`, `builtin_version` 0.10.4).
- `skill.SourcesKey` (`steermi-sources`, optional, comma separated) with
  `Skill.Sources` / `Skill.WantsSource`: extra sources a skill asks the host
  to pin; `related-docs` (`SourceRelatedDocs`) asks for the subject page's
  related pages. Unknown values are ignored, never refused.
- `flow.BuiltinGraph(version)` / `IsBuiltinVersion`: the built-in graph a
  run pins (`system:1`, `system:doc:1`, `system:doc:2`). `flow.DocVersionV1`
  (`system:doc:1`, one Plan step, unchanged) stays resolvable for pinned
  runs.
- `Run.DroppedFindings` (`dropped_findings`, omitted when zero) and the
  internal `Command.DroppedFindings` (never decoded from a command body):
  how many submitted findings the host dropped before `SubmitFindings`
  (docs page runs: quotes that do not occur in the pinned texts). A
  negative count is refused. Not part of the evidence digest; runs that
  dropped nothing keep their shape.
- `activity.DismissFinding` (`dismiss_finding`, public) with
  `Command.FindingID` (`finding_id`, omitted when empty) and a required reason
  (trimmed, at most `MaxDismissalReasonRunes` = 600): the run's owner or an
  owner/admin, as a person (not a viewer, not a machine purpose), sets one
  open finding of a submitted or completed findings run aside
  (`Finding.DismissalReason`); a run with a blocker is stale. The guard
  table admits it only while an open finding is left, so `AllowedCommands`
  lists it. An unknown finding id is invalid; an already dismissed one is a
  conflict. The run's state, recommendation and summary are unchanged.
- `Run.EvidenceDigest` ignores dismissal reasons (a dismissal is a person's
  note, not evidence): decisions stay valid and a followed flow hop keeps its
  key. Runs without dismissals hash exactly as before.
- Dismissals never change a run's outcome, in any state: `Run.Outcome`,
  `AnyAtOrAbove` (loop `stop_below`) and `Fingerprint` (loop stall
  detection) count dismissed findings like any other. Dismissals only shape
  what successors work from (hosts pass the kept findings) and what people
  see. Before this release nothing could set `DismissalReason`, so no
  existing outcome, fingerprint or digest changes.
- `SubmitFindings` clears `DismissalReason` on every submitted finding (only
  a person dismisses; cleared rather than refused so older runners keep
  working) and refuses duplicate finding ids (`ErrValidation`).
- `testdata/compat/dismiss_finding.json`: the command's wire shape and a
  docs page findings run with one dismissed finding (new file; existing
  goldens unchanged).
- `testdata/compat/dropped_findings.json`: a docs page findings run with a
  dropped count (new file; existing goldens unchanged).
- `testdata/compat/doc_page_v2.json`: the `system:doc:2` default docs page
  flow (shape, digest, page rules, hops) and the docs skills' digests.
- `testdata/compat/doc_page.json`: a docs page findings run, its evidence
  digest and capabilities, the default docs page flow and a docs page flow
  with page triggers (shape and digest).
- `activity.FlowRef`: optional `rule` and `arm` (`Rule`, `Arm`): the host's
  flow assignment rule that chose the flow when the chain was placed and,
  for a split rule, the chosen arm. Hosts set them on a chain's first run;
  `flow.Resolved.Ref` carries them to follow-ups on the same version. Both
  are omitted when empty, so existing refs, stored runs and every digest
  are unchanged (no digest covers the flow ref). Reporting only: they never
  decide successors. Older readers ignore the keys; an older host that
  rewrites a run drops them (the service should ship first; the CLI never
  reads them).
- `testdata/compat/flow_attribution.json`: an unattributed ref, an
  attributed one and its successor (new file; existing goldens unchanged).
- Quality loops on evidence (all fields optional, omitted when empty, so
  pinned flow versions, stored runs and their digests are unchanged):
  - `activity.LoopState.Ledger` (`[]LoopRound`: per round the steps that ran,
    `LoopStep` with run, node, name, runner, revision, commit, fingerprint,
    `tried`, chain `cost_total`, passed required checks and `Red` reasons:
    open findings at or above `stop_below`, failed required checks with the
    failed jobs or the summary's first line and the details link).
    `LoopStepOf(run)` builds a step; `LedgerWith` adds one (last 6 rounds, 8
    steps per round, 10 reds, 32 KB encoded: older rounds lose texts first);
    `Run.Ledger()` is the pinned ledger plus the run's own step (for run
    views); `RoundCosts` derives each round's spend.
  - `flow.Resolved.RefVia(version, node, from, via)`: `Ref` for a successor
    started by a command. Inside the same loop it adds `from`'s step to the
    round (not for `retry`), and a `next` over `from`'s pinned failed-check
    hop counts as a round (iteration + 1, `CheckFingerprint` recorded).
    `retry` and `refine` never count. `Ref` is `RefVia(…, "")`.
  - Failed-check rounds: a code step with `requires.checks` inside a loop
    pins `hops.repeat` (`{node: the step, back: true, auto: on_failed_check
    = auto}`, `FlowRef.HasRepeatHop`). `FlowNext` follows it only when
    `Run.ChecksFailed()`; pending or missing checks give no hop (the run
    waits, `Run.WaitingForChecks`), and a green re-run of the same commit
    makes the outcome `done`. `LoopState.Stop` stalls on a failed-check
    fingerprint repeated `stall_rounds` times (`loop_stalled`). Runs without
    the pinned hop and code steps outside loops keep the old repeat.
  - `LoopPolicy.StallMatch` (`stall_match`: `exact` (default) | `location`,
    `FingerprintBy`: location compares severity and location without line
    numbers and ignores wording; location-less findings compare exactly) and
    `LoopPolicy.OnFailedCheck` (`on_failed_check`: `ask` (default) | `auto`);
    `validateLoop` refuses other values. `Graph.HasAuto` also reports loops
    with `on_failed_check: auto`, so hosts apply their auto-edge policy.
  - `activity.Check`: `details_url` (absolute https without userinfo, else
    dropped), `summary` (≤ 2 KB) and `failed_jobs` (≤ 10 names of ≤ 100
    characters, sorted), cleaned by `CleanCheckDetails` in `RecordCheck`
    (redacted, markdown images, links and bare URLs stripped). A check with
    details has a different evidence digest than the same check without.
  - `Run.RequiredCheckResults`, `Run.ChecksFailed`, `Run.FailedChecks`,
    `CheckFingerprint` (name + failed jobs, so a GitLab `pipeline` failing in
    other jobs is another problem).
  - `Run.Tried` / `Command.Tried` (`tried`, ≤ 300 characters, `Submit` and
    `SubmitFindings`; a label, never a stop input) and `Finding.Expected` /
    `Observed` (≤ 300 characters each, validated with the references).
  - `flow.CheckFailed` (`check_failed`) scripts a failed required check in
    the simulator, which now places successors with `RefVia(…, next)`.
  - `redact`: the credential patterns of the CLI (`String`, `Bytes`), shared
    by the service and the CLI (which switches on its next contracts bump).
  - `testdata/compat/loop_ledger.json` (new file; existing goldens unchanged).

### Changed

- `flow.DefaultVersion` is `system:2` and `flow.Default()` returns its graph:
  the inner loop edges (build → review, review → build) have no `start`,
  the quality loop has `advance: auto`, Review has `location: cloud`.
  Plan → loop still asks. It is written out as its own graph, never derived
  from `system:1`.
- `flow.Resolved.Hop` ignores `start` on an edge between two steps of the
  same loop (the loop's `advance` decides) and fills `FlowHop.Rule`;
  `Resolved.Validate` refuses `start` on such edges. Pinned versions are
  resolved, never validated.
- `activity.Run.AutoHop` is `hop.Auto && StepMode != ask && hop.Location ==
  cloud` (plus the loop stops); it no longer reads the run's own location,
  so a local run continues into a cloud step and a hop pinned local (or not
  resolved) always waits. The `PurposeFlow` guard (`flowGuard`) is the only
  place it is decided: `Run.Successor` admits the flow advancer only while
  it holds and places the successor at the hop's location; `NewRun` takes
  that placement and starts a `PurposeFlow` successor `ready` without
  re-deriving it.
- "Same loop" is one rule (an edge whose ends are both steps of one loop)
  shared by `Resolved.Hop`, validation, `Graph.HasAutoOutsideLoops` and
  `flow.Default()`. Its ends suffice: a loop body holds only agent steps
  and validation refuses any path step → status → step of the same loop
  (`TestNoStatusBetweenStepsOfOneLoop`).
- Flow defaults have one spelling: an explicit `inherit` location or `ask`
  advance is normalized to empty in one place that decoded graphs
  (`UnmarshalJSON`) and Go-built graphs (`Resolve`, `Digest`) all pass, so
  both spellings are one flow and one digest and hops pin `location_rule`
  `""` for inherit, never `inherit`.
- One "owner, as a person" rule (`ownerAsPerson`) for `take_local`,
  `resume_cloud`, `retry` and the location choice.
- `OutputRef`, `RefKind` and the step-mode / blocker-detail / command
  choice rules moved out of `activity/state.go` into `output_ref.go` and
  `state_choices.go` (no API change).
- The `TakeLocal` / `ResumeCloud` guard comment: a suggestion moves with
  `confirm`'s location.
- `testdata/compat`: `skills_flows.json`, `doc_page.json`
  (`work_item_default_digest`), `flow_attribution.json` and
  `loop_ledger.json` follow `system:2` (inner hops carry `in_loop`).
  `loop_ledger.json` `old_build` now pins `system:1`: its hops are v0.2.0's
  except the new `in_loop: true` on the inner hop; `auto` stays absent
  (false). `flow_run_ux.json` pins `blocker_detail` on an interrupted run,
  the successor placement (`step_mode` `""` for flow), `can_choose_location`
  and the paused reasons, and asserts `system:1`'s digest equals v0.2.0's
  default.
- `flow.DefaultDocVersion` is `system:doc:2` and `DefaultFor(doc_page)`
  returns its graph: Docs reconcile (page trigger `published`, ask) →
  `changes_requested` (ask) → Docs fix → End; `approved` → End. Hosts that
  compared pinned versions with `DefaultDocVersion` resolve them through
  `BuiltinGraph` instead. `doc_page.json` keeps locking `system:doc:1`
  (unchanged bytes).
- `testdata/compat/skills_flows.json`: `builtin_version` 0.10.0 and the two
  docs skills added; existing digests unchanged.
- `testdata/compat/skills_flows.json`: `steermi:plan` and `steermi:review`
  list `doc_page` in `starts_from` (derived from their result; skill digests
  and the default flow are unchanged). Hosts that list skills per subject
  start offering them on docs pages; older CLIs are unaffected.
- `skill/builtin` 0.9.0: `steermi:org-design`, `steermi:initiative-planning`
  and `steermi:sprint-planning` declare `steermi-effort: medium`, so a host
  that floors effort by the skill (Steermi cloud runs) gives them at least
  medium while lighter skills keep the organization's default.

### Removed

- `activity.LoopPolicy.OnFailedCheck` (`on_failed_check`) and
  `FailedCheckAsk` / `FailedCheckAuto`: the failed-check repeat hop follows
  the loop's `advance`. Stored flows carrying `on_failed_check` no longer
  decode (graphs decode strictly).
- `flow.Graph.HasAuto`, replaced by `HasAutoOutsideLoops` (only `start:
  auto` edges outside loops, the automation the host's auto-edge policy
  gates).

## 0.1.0 - 2026-11-10

First public release.

### Added

- `activity`: runners (`answer`, `code`, `findings`) and their definitions,
  capability allowlists (`CapabilitiesFor`), the run state machine (`NewRun`,
  `Run.Apply`, `Run.AllowedCommands`, `Run.Successor`), evidence digests
  (`Digest`, `Run.EvidenceDigest`), flow and skill refs pinned on a run, and
  board rule evaluation (`EvaluateRule`).
- `skill`: skills as a folder of text files with `SKILL.md` (Agent Skills
  format) as the entry point: front matter parsing that preserves unknown
  keys, folder and zip import with size, path and text-only limits, zip
  export, validation, digests and capability narrowing. A skill declares what
  it hands back (`Result`, `metadata.steermi-result`); its runner and where
  it can start are derived from that.
- `skill/builtin`: Steermi's built-in skills, version 0.8.0 (`steermi:plan`,
  `steermi:build`, `steermi:review` and the workspace skills).
- `skill/inputs`: the start form a skill can ship (`inputs.schema.json`), a
  closed JSON Schema 2020-12 subset.
- `skill/board`: the board definition (`board.yaml`) for skills that hand
  back a board.
- `flow`: delivery flow graphs v3 (agent steps, quality loops, status,
  approval and end nodes, outcome edges), validation, the default flow,
  pinned refs with resolved hops and loop state, compiled board rules and a
  simulator.
- `hint`: a model tier and effort suggestion for a run (`hint.For`,
  `hint.FromRun`).
- `locallaunch`: launch IDs, device secrets and their hashes, PKCE S256,
  launch branch names and the agent a CLI reports on finish.
- Compatibility corpus (`testdata/compat`) covering wire shapes, digests,
  capability allowlists, built-in skill digests, launch identifiers and
  authorization boundaries.
- Runnable lifecycle example (`activity/example_test.go`).
