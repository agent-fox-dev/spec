package specgen

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/agent-fox-dev/agentkit-go/core"
	"github.com/agent-fox-dev/agentkit-go/schema"
	"github.com/agent-fox-dev/agentkit-go/workspace"

	"github.com/agent-fox-dev/spec/afspec"
	"github.com/agent-fox-dev/spec/internal/agentrun"
	"github.com/agent-fox-dev/spec/internal/project"
)

// ToolSubmitArchitecture is the terminating tool of the optional
// architecture phase.
const ToolSubmitArchitecture = "submit_architecture"

// maxTokens caps one model response of any phase, clamped to the model's own
// ceiling by the catalog.
//
// The cap is spent on the thinking and the reply together, and a phase's reply
// is one tool call that carries the whole document. At xhigh and max the model
// thinks most of that document through before it writes it, so a cap sized to
// the document alone is gone before the call begins; the response then ends
// with no tool call and the phase with no result. The API advises 64K at those
// efforts, and a phase can be run at either whatever its tier says
// (--effort, --phase-model). A truncated artifact is a validation failure
// rather than a shorter answer, so no phase gets less.
//
// It is the default: --max-tokens replaces it for every phase of a run.
const maxTokens = 65536

// author is the model-driven half of this package: the steps where judgment
// is required and nothing else.
//
// Keeping it an interface is what makes the split checkable — a test swaps in
// a scripted provider and the pipeline does not notice.
type author interface {
	WritePRD(context.Context, prdRequest) (PRD, agentrun.Result, error)
	GenerateArtifact(context.Context, artifactRequest) (map[string]any, agentrun.Result, error)
	WriteArchitecture(context.Context, architectureRequest) (string, agentrun.Result, error)
}

// reviewer is the model-driven half of the adversarial review: a phase that
// looks for a PRD's flaws, and one that answers them. It is its own
// interface, beside author, so the pipeline's existing author fakes need no
// review methods.
type reviewer interface {
	Review(context.Context, reviewRequest) ([]Finding, agentrun.Result, error)
	Revise(context.Context, revisionRequest) (PRD, []Disposition, agentrun.Result, error)
	// ReviewPlan and RevisePlan review and revise a package's plan, as Review
	// and Revise do its PRD; ReviewPlan also says how many findings it
	// dropped before triage.
	ReviewPlan(context.Context, planReviewRequest) ([]Finding, int, agentrun.Result, error)
	RevisePlan(context.Context, planRevisionRequest) (afspec.PartialSpec, []Disposition, agentrun.Result, error)
}

// agentAuthor runs the review phases too, against the same Runner.
var _ reviewer = (*agentAuthor)(nil)

type prdRequest struct {
	Root         string
	SourceKind   string
	SourceOrigin string
	Input        string
	// Context is the caller's rendered --context block, or "". It qualifies
	// the input and is shown with it, never merged into it.
	Context   string
	Profile   project.Profile
	Landscape []afspec.SpecMeta
	// SpecRoot is the directory the specs live in, relative to Root.
	SpecRoot string
	// Steering is the body of the project's steering.md, or "", and
	// SteeringVersion its version, or "" when it is unversioned. The
	// steering's amendment record is never carried.
	Steering        string
	SteeringVersion string
	// Split is set when the PRD is one scope of a decided split: the plan
	// and the index of the scope to write. Nil for an undivided input.
	Split *splitContext
	// RepoMap is the repository map built once for the run, or "" when it
	// is disabled or could not be built.
	RepoMap string
	// Document is what the PRD document the input is says beyond its
	// render, nil for any other input: the phase is told it, and its tool
	// holds the PRD to the document's intent.
	Document *documentInput
}

// prefix is the PRD phase's cached prefix: the input, the caller's context
// and what the document says beyond its render, the same for every scope of
// a split.
func (req prdRequest) prefix() string {
	return prdInputPrompt(req.Root, req.SourceKind, req.SourceOrigin, req.Input, req.Context, req.Document.block())
}

// task is the PRD phase's task, after its cached prefix: the existing
// specs, and either the scope of a decided split it writes or, for the whole
// input, the PRD document's parts to start its split from.
func (req prdRequest) task() string {
	split := splitBlock(req.Split) + req.Document.forScope(req.Split).seedBlock()
	return prdUserPrompt(req.Root, landscapeBlock(req.Landscape, req.SpecRoot), split)
}

// submitTool is the PRD phase's terminating tool, holding the PRD to what the
// document says; only the phase of the whole input to its parts.
func (req prdRequest) submitTool(sink *prdSink, ws *workspace.Workspace) core.Tool {
	return submitPRDTool(sink, ws, req.Document.forScope(req.Split))
}

// reviewRequest is what a review phase is sent: what the PRD phase saw, and
// the PRD it wrote as it stands now.
type reviewRequest struct {
	Root         string
	SourceKind   string
	SourceOrigin string
	Input        string
	// Context is the caller's rendered --context block, or "".
	Context   string
	Profile   project.Profile
	Landscape []afspec.SpecMeta
	// SpecRoot is the directory the specs live in, relative to Root.
	SpecRoot string
	// Steering is the body of the project's steering.md, or "", and
	// SteeringVersion its version, or "" when it is unversioned. The
	// steering's amendment record is never carried.
	Steering        string
	SteeringVersion string
	// RepoMap is the run's repository map, or "".
	RepoMap string
	// PRD is the PRD under review: the PRD phase's, or the last revision's.
	PRD PRD
	// Split is set when the PRD is one scope of a split.
	Split *splitContext
	// Round is this round's number, from 1, and Limit the most rounds the
	// PRD gets.
	Round, Limit int
	// Earlier are the findings of the rounds before this one, with their
	// dispositions and reasons.
	Earlier []Finding
	// Document is what the run's PRD document says, nil for any other input:
	// a revision is held to its intent as the PRD phase was.
	Document *documentInput
}

// revisionRequest is what a revision phase is sent: what the review was
// sent, and the findings it raised.
type revisionRequest struct {
	reviewRequest
	// Findings are this round's findings, with their ids.
	Findings []Finding
}

type artifactRequest struct {
	Step     afspec.GenerationStep
	SpecID   string
	SpecName string
	// SpecProfile is the package's profile, afspec.ProfileLite or "" for
	// full, which the requirements step is told and held to.
	SpecProfile string
	Root        string
	PRD         string
	Profile     project.Profile
	Landscape   []afspec.SpecMeta
	// SpecRoot is the directory the specs live in, relative to Root.
	SpecRoot string
	// Steering is the body of the project's steering.md, or "", and
	// SteeringVersion its version, or "" when it is unversioned. The
	// steering's amendment record is never carried.
	Steering        string
	SteeringVersion string
	// Partial carries the artifacts produced so far. The submit handler
	// validates against it and writes the accepted artifact back into it.
	Partial *afspec.PartialSpec
	// RelevantFiles carries the files the PRD phase found important, so
	// the generation prompt can include them.
	RelevantFiles []RelevantFile
	// RepoMap is the run's repository map, or "".
	RepoMap string
	// CodebaseNotes are what the PRD phase learned reading the code, or "".
	CodebaseNotes string
	// Actors are the actors of the specs that exist, for the requirements
	// step, whose execution paths the cross-spec rules check. Empty for the
	// other steps.
	Actors []specActors
	// Dependencies are the numbers of the packages the tasks must depend on:
	// those the PRD document points at. The tasks step's submission is
	// turned back without one of them.
	Dependencies []string
}

type architectureRequest struct {
	SpecID        string
	SpecName      string
	Root          string
	PRD           string
	Partial       *afspec.PartialSpec
	RelevantFiles []RelevantFile
	// Profile and Steering complete, with RepoMap, what every phase of the
	// run is told about the project.
	Profile         project.Profile
	Steering        string
	SteeringVersion string
	// RepoMap is the run's repository map, or "".
	RepoMap string
	// CodebaseNotes are what the PRD phase learned reading the code, or "".
	CodebaseNotes string
}

// agentAuthor runs the phases against the configured model.
type agentAuthor struct {
	runner *agentrun.Runner
	ws     *workspace.Workspace
	// codeSearch grants the code_search tool to every phase this author runs.
	// Run sets it once, from Options.Index.
	codeSearch bool
	// left is what a phase may still spend of the run's total budget when it
	// starts, 0 for no such limit. Run sets it; nil is no limit.
	left func() float64
}

// run runs one phase, under what is left of the run's total budget.
func (a *agentAuthor) run(ctx context.Context, p agentrun.Phase) (agentrun.Result, error) {
	if a.left != nil {
		p.MaxBudgetUSD = a.left()
	}
	return a.runner.Run(ctx, p)
}

func (a *agentAuthor) WritePRD(ctx context.Context, req prdRequest) (PRD, agentrun.Result, error) {
	var sink prdSink
	res, err := a.run(ctx, agentrun.Phase{
		Name:               "prd",
		Kind:               agentrun.PhasePRD,
		System:             prdSystemPrompt() + runContextBlock(req.Profile.LanguageBlock(), req.Steering, req.SteeringVersion, req.RepoMap),
		Prefix:             req.prefix(),
		User:               req.task(),
		RepoMap:            req.RepoMap,
		Terminator:         ToolSubmitPRD,
		Custom:             []core.Tool{req.submitTool(&sink, a.ws)},
		BuiltinTools:       agentrun.WithCodeSearch(agentrun.ReadOnlyFileTools, a.codeSearch),
		MaxTokens:          maxTokens,
		LoadProjectContext: true,
	})
	if err != nil {
		return PRD{}, res, err
	}
	prd, ok := sink.get()
	if !ok {
		return PRD{}, res, agentrun.NoResultError("prd", ToolSubmitPRD, res)
	}
	return prd, res, nil
}

// Review runs one review phase: a fresh conversation that looks for the
// PRD's flaws and submits them, possibly none.
func (a *agentAuthor) Review(ctx context.Context, req reviewRequest) ([]Finding, agentrun.Result, error) {
	var sink reviewSink
	res, err := a.run(ctx, a.reviewPhase(agentrun.PhasePRDReview, prdReviewSystemPrompt(),
		prdReviewUserPrompt(req), req, ToolSubmitPRDReview, newReviewTool(&sink, req.Round, req.Earlier, req.Steering)))
	if err != nil {
		return nil, res, err
	}
	findings, ok := sink.get()
	if !ok {
		return nil, res, agentrun.NoResultError(agentrun.PhasePRDReview, ToolSubmitPRDReview, res)
	}
	return findings, res, nil
}

// ReviewPlan runs one plan review phase: a fresh conversation that reads the
// PRD, the rendered plan and its grounding facts, never the input, and
// submits the plan's flaws, each under a rubric of the plan's.
func (a *agentAuthor) ReviewPlan(ctx context.Context, req planReviewRequest) ([]Finding, int, agentrun.Result, error) {
	var sink reviewSink
	res, err := a.run(ctx, a.reviewPhase(agentrun.PhasePlanReview, planReviewSystemPrompt(),
		planReviewUserPrompt(req), req.reviewRequest, ToolSubmitPlanReview,
		newPlanReviewTool(&sink, req.Round, req.Earlier, req.Plan, req.Facts, req.Steering)))
	if err != nil {
		return nil, 0, res, err
	}
	findings, ok := sink.get()
	if !ok {
		return nil, 0, res, agentrun.NoResultError(agentrun.PhasePlanReview, ToolSubmitPlanReview, res)
	}
	return findings, sink.droppedCount(), res, nil
}

// RevisePlan runs one plan revision phase: another fresh conversation, which
// answers every finding of the round and submits the two revised plan
// artifacts.
func (a *agentAuthor) RevisePlan(ctx context.Context, req planRevisionRequest) (afspec.PartialSpec, []Disposition, agentrun.Result, error) {
	var sink planRevisionSink
	res, err := a.run(ctx, a.reviewPhase(agentrun.PhasePlanRevision, planRevisionSystemPrompt(),
		planRevisionUserPrompt(req), req.reviewRequest, ToolSubmitPlanRevision,
		newPlanRevisionTool(&sink, req.PRD, req.Plan, req.Findings, a.ws,
			joinAudits(req.Profile.AuditTasks, dependencyAudit(req.Dependencies)))))
	if err != nil {
		return afspec.PartialSpec{}, nil, res, err
	}
	plan, dispositions, ok := sink.get()
	if !ok {
		return afspec.PartialSpec{}, nil, res, agentrun.NoResultError(agentrun.PhasePlanRevision, ToolSubmitPlanRevision, res)
	}
	return plan, dispositions, res, nil
}

// Revise runs one revision phase: another fresh conversation, which answers
// every finding of the round and submits the revised PRD.
func (a *agentAuthor) Revise(ctx context.Context, req revisionRequest) (PRD, []Disposition, agentrun.Result, error) {
	var sink revisionSink
	res, err := a.run(ctx, a.reviewPhase(agentrun.PhasePRDRevision, prdRevisionSystemPrompt(),
		prdRevisionUserPrompt(req), req.reviewRequest, ToolSubmitPRDRevision,
		newRevisionTool(&sink, req.PRD, req.Findings, req.Input, a.ws, req.Document)))
	if err != nil {
		return PRD{}, nil, res, err
	}
	prd, dispositions, ok := sink.get()
	if !ok {
		return PRD{}, nil, res, agentrun.NoResultError(agentrun.PhasePRDRevision, ToolSubmitPRDRevision, res)
	}
	return prd, dispositions, res, nil
}

// reviewPhase is a review or revision phase: the run context every phase
// ends its system prompt with, and the read-only tools every phase has.
func (a *agentAuthor) reviewPhase(kind, system, user string, req reviewRequest, terminator string, tool core.Tool) agentrun.Phase {
	return agentrun.Phase{
		Name:               kind,
		Kind:               kind,
		System:             system + runContextBlock(req.Profile.LanguageBlock(), req.Steering, req.SteeringVersion, req.RepoMap),
		User:               user,
		RepoMap:            req.RepoMap,
		Terminator:         terminator,
		Custom:             []core.Tool{tool},
		BuiltinTools:       agentrun.WithCodeSearch(agentrun.ReadOnlyFileTools, a.codeSearch),
		MaxTokens:          maxTokens,
		LoadProjectContext: true,
	}
}

func (a *agentAuthor) GenerateArtifact(ctx context.Context, req artifactRequest) (map[string]any, agentrun.Result, error) {
	toolSchema, err := ArtifactSchema(req.Step)
	if err != nil {
		return nil, agentrun.Result{Name: string(req.Step)}, err
	}
	var audit func(map[string]any) error
	if req.Step == afspec.StepTasks {
		audit = joinAudits(req.Profile.AuditTasks, dependencyAudit(req.Dependencies))
	}

	var sink artifactSink
	name := ArtifactToolName(req.Step)
	res, err := a.run(ctx, agentrun.Phase{
		Name:   "generate:" + string(req.Step),
		Kind:   string(req.Step),
		System: generationSystemPrompt() + runContextBlock(req.Profile.LanguageBlock(), req.Steering, req.SteeringVersion, req.RepoMap),
		User: generationUserPrompt(req.Step, req.SpecID, req.SpecName, req.Root, req.PRD,
			codebaseNotesBlock(req.CodebaseNotes), landscapeBlock(req.Landscape, req.SpecRoot)+actorsBlock(req.Actors),
			priorArtifactsBlock(*req.Partial, req.Step), relevantFilesBlock(req.RelevantFiles)+profileBlock(req.Step, req.SpecProfile)),
		RepoMap:    req.RepoMap,
		Terminator: name,
		Custom: []core.Tool{
			submitArtifactTool(req.Step, toolSchema, req.Partial, &sink, audit),
			patchArtifactTool(req.Step, req.Partial, &sink, audit),
		},
		BuiltinTools:       agentrun.WithCodeSearch(agentrun.ReadOnlyFileTools, a.codeSearch),
		MaxTokens:          maxTokens,
		LoadProjectContext: true,
	})
	if err != nil {
		return nil, res, withRejections(err, &sink)
	}
	content, ok := sink.get()
	if !ok {
		return nil, res, withRejections(agentrun.NoResultError(string(req.Step), name, res), &sink)
	}
	return content, res, nil
}

func (a *agentAuthor) WriteArchitecture(ctx context.Context, req architectureRequest) (string, agentrun.Result, error) {
	var sink textSink
	user := fill(template("architecture_user.md"), map[string]string{
		"spec_id":              req.SpecID,
		"spec_name":            req.SpecName,
		"root":                 req.Root,
		"prd":                  strings.TrimSpace(req.PRD),
		"notes_block":          codebaseNotesBlock(req.CodebaseNotes),
		"relevant_files_block": relevantFilesBlock(req.RelevantFiles),
		"prior_block":          priorArtifactsBlock(*req.Partial, afspec.StepTasks) + renderTasks(req.Partial),
	})
	res, err := a.run(ctx, agentrun.Phase{
		Name:               "architecture",
		Kind:               agentrun.PhaseArchitecture,
		System:             generationSystemPrompt() + runContextBlock(req.Profile.LanguageBlock(), req.Steering, req.SteeringVersion, req.RepoMap),
		User:               user,
		RepoMap:            req.RepoMap,
		Terminator:         ToolSubmitArchitecture,
		Custom:             []core.Tool{submitArchitectureTool(&sink)},
		BuiltinTools:       agentrun.WithCodeSearch(agentrun.ReadOnlyFileTools, a.codeSearch),
		MaxTokens:          maxTokens,
		LoadProjectContext: true,
	})
	if err != nil {
		return "", res, err
	}
	doc, ok := sink.get()
	if !ok {
		return "", res, agentrun.NoResultError("architecture", ToolSubmitArchitecture, res)
	}
	return doc, res, nil
}

// renderTasks appends the tasks artifact, which priorArtifactsBlock does not
// emit for any generation step because no step follows it.
func renderTasks(partial *afspec.PartialSpec) string {
	if partial == nil || partial.Tasks == nil {
		return ""
	}
	raw, err := compactJSON(partial.Tasks)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("\n## tasks.json\n\n```json\n%s\n```\n", raw)
}

// sink is the guarded destination a phase's tool handler writes its one
// result into: the handler may run on another goroutine than the phase that
// reads it.
type sink[T any] struct {
	mu   sync.Mutex
	val  T
	done bool
}

func (s *sink[T]) set(v T) {
	s.mu.Lock()
	s.val, s.done = v, true
	s.mu.Unlock()
}

func (s *sink[T]) get() (T, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.val, s.done
}

// textSink is the guarded destination of a phase whose result is one document.
type textSink = sink[string]

func submitArchitectureTool(sink *textSink) core.Tool {
	return core.Tool{
		Name:        ToolSubmitArchitecture,
		Description: "Submit the architecture document and end this phase. Call this once.",
		InputSchema: schema.Object(
			schema.Prop("document", schema.String(
				"The complete architecture document in Markdown, starting with a level-1 heading.")),
		),
		Terminating: true,
		PromptGuidelines: []string{
			"Submit the document by calling " + ToolSubmitArchitecture + "; do not write it as prose.",
		},
		Execute: func(_ context.Context, in json.RawMessage) core.ToolResult {
			var payload struct {
				Document string `json:"document"`
			}
			if err := json.Unmarshal(in, &payload); err != nil {
				return core.ErrResult("invalid_arguments", err.Error())
			}
			if strings.TrimSpace(payload.Document) == "" {
				return core.ErrResult("empty_document",
					"document is empty. Submit the complete architecture document.")
			}
			sink.set(payload.Document)
			res := core.OKResult(map[string]any{"accepted": true})
			res.Terminate = true
			return res
		},
	}
}

// withRejections adds what a generation phase was stuck on to the error that
// ended it, so "no result" says that the model's submissions kept failing
// validation and why. The category is kept.
func withRejections(err error, sink *artifactSink) error {
	if d := sink.rejectionDetail(); d != "" {
		return fmt.Errorf("%w (%s)", err, d)
	}
	return err
}
