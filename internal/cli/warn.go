package cli

import "github.com/agent-fox-dev/spec/envelope"

// The declared warning codes, which are defined in package envelope so that a
// program reading the output can name them. Every declared code has exactly
// one stage in warnStages, so a code cannot be used without a stage, and
// cannot be recorded against two different stages by accident. A call site
// that fits none of them gets a new constant in package envelope and in
// warnStages, never a bare string.
const (
	WarnInputTruncated           = envelope.WarnInputTruncated
	WarnInputLooksLikePath       = envelope.WarnInputLooksLikePath
	WarnCommentsUnreadable       = envelope.WarnCommentsUnreadable
	WarnCommentsTruncated        = envelope.WarnCommentsTruncated
	WarnPRDStatusDraft           = envelope.WarnPRDStatusDraft
	WarnPRDSpecRefUnknown        = envelope.WarnPRDSpecRefUnknown
	WarnPRDSplitSuggested        = envelope.WarnPRDSplitSuggested
	WarnPRDSplitIncomplete       = envelope.WarnPRDSplitIncomplete
	WarnEffortClamped            = envelope.WarnEffortClamped
	WarnCodeSearchUnavailable    = envelope.WarnCodeSearchUnavailable
	WarnSpecsDirUnreadable       = envelope.WarnSpecsDirUnreadable
	WarnProjectLanguageUnknown   = envelope.WarnProjectLanguageUnknown
	WarnSteeringMalformed        = envelope.WarnSteeringMalformed
	WarnNameFlagIgnored          = envelope.WarnNameFlagIgnored
	WarnRepoMapBuildFailed       = envelope.WarnRepoMapBuildFailed
	WarnScopeRenamed             = envelope.WarnScopeRenamed
	WarnScopeRenumbered          = envelope.WarnScopeRenumbered
	WarnScopeCountMismatch       = envelope.WarnScopeCountMismatch
	WarnRelevantFilesUnavailable = envelope.WarnRelevantFilesUnavailable
	WarnToolErrors               = envelope.WarnToolErrors
	WarnSplitPlanForeign         = envelope.WarnSplitPlanForeign
	WarnSplitPlanUnreadable      = envelope.WarnSplitPlanUnreadable
	WarnSplitPlanStale           = envelope.WarnSplitPlanStale
	WarnSplitPlanUpdateFailed    = envelope.WarnSplitPlanUpdateFailed
	WarnSplitPlanNotRemoved      = envelope.WarnSplitPlanNotRemoved
	WarnArchitectureNotWritten   = envelope.WarnArchitectureNotWritten
	WarnActivationFailed         = envelope.WarnActivationFailed
	WarnCommentNotPosted         = envelope.WarnCommentNotPosted
	WarnOutputNotWritten         = envelope.WarnOutputNotWritten
	WarnPRDReviewIncomplete      = envelope.WarnPRDReviewIncomplete
	WarnPlanReviewSkipped        = envelope.WarnPlanReviewSkipped
	WarnPlanReviewIncomplete     = envelope.WarnPlanReviewIncomplete
	WarnSpecInvalid              = envelope.WarnSpecInvalid
	WarnSectionAbsent            = envelope.WarnSectionAbsent
	WarnOverBudget               = envelope.WarnOverBudget
	WarnTaskNotReady             = envelope.WarnTaskNotReady
	WarnTaskStateForced          = envelope.WarnTaskStateForced
	WarnTasksOpen                = envelope.WarnTasksOpen
	WarnSupersedesNotRecorded    = envelope.WarnSupersedesNotRecorded
	WarnGateNotRecorded          = envelope.WarnGateNotRecorded
	WarnEvidenceCommandMissing   = envelope.WarnEvidenceCommandMissing
	WarnEvidenceLogNotWritten    = envelope.WarnEvidenceLogNotWritten
	WarnEvidenceRedNotStored     = envelope.WarnEvidenceRedNotStored
	WarnEvidenceNoRed            = envelope.WarnEvidenceNoRed
	WarnEvidenceTestChanged      = envelope.WarnEvidenceTestChanged
	WarnEvidenceFilesUnnamed     = envelope.WarnEvidenceFilesUnnamed
	WarnEvidenceTouchesUnhashed  = envelope.WarnEvidenceTouchesUnhashed
	WarnEvidenceNoTree           = envelope.WarnEvidenceNoTree
	WarnTaskEvidenceForced       = envelope.WarnTaskEvidenceForced
	WarnEvidenceMutationLow      = envelope.WarnEvidenceMutationLow
	WarnEvidenceMutationNotRun   = envelope.WarnEvidenceMutationNotRun
)

// warnStages is the one place a code's stage is decided.
var warnStages = map[WarnCode]string{
	WarnInputTruncated:           "input",
	WarnInputLooksLikePath:       "input",
	WarnCommentsUnreadable:       "input",
	WarnCommentsTruncated:        "input",
	WarnPRDStatusDraft:           "input",
	WarnEffortClamped:            "preflight",
	WarnCodeSearchUnavailable:    "preflight",
	WarnSpecsDirUnreadable:       "preflight",
	WarnProjectLanguageUnknown:   "preflight",
	WarnSteeringMalformed:        "preflight",
	WarnNameFlagIgnored:          "usage",
	WarnRepoMapBuildFailed:       "repo_map",
	WarnScopeRenamed:             "prd",
	WarnScopeRenumbered:          "scaffold",
	WarnPRDSpecRefUnknown:        "prd",
	WarnPRDSplitSuggested:        "prd",
	WarnPRDSplitIncomplete:       "prd",
	WarnScopeCountMismatch:       "prd",
	WarnRelevantFilesUnavailable: "prd",
	WarnToolErrors:               "phase",
	WarnSplitPlanForeign:         "split",
	WarnSplitPlanUnreadable:      "split",
	WarnSplitPlanStale:           "split",
	WarnSplitPlanUpdateFailed:    "split",
	WarnSplitPlanNotRemoved:      "split",
	WarnArchitectureNotWritten:   "write",
	WarnActivationFailed:         "activate",
	WarnCommentNotPosted:         "report",
	WarnOutputNotWritten:         "emit",
	WarnPRDReviewIncomplete:      "prd_review",
	WarnPlanReviewSkipped:        "plan_review",
	WarnPlanReviewIncomplete:     "plan_review",
	WarnSpecInvalid:              "validate",
	WarnSectionAbsent:            "render",
	WarnOverBudget:               "render",
	WarnTaskNotReady:             "task",
	WarnTaskStateForced:          "task",
	WarnTasksOpen:                "status",
	WarnSupersedesNotRecorded:    "status",
	WarnGateNotRecorded:          "gate",
	WarnEvidenceCommandMissing:   "validate",
	WarnEvidenceLogNotWritten:    "evidence",
	WarnEvidenceRedNotStored:     "evidence",
	WarnEvidenceNoRed:            "task",
	WarnEvidenceTestChanged:      "task",
	WarnEvidenceFilesUnnamed:     "task",
	WarnEvidenceTouchesUnhashed:  "task",
	WarnEvidenceNoTree:           "task",
	WarnTaskEvidenceForced:       "task",
	WarnEvidenceMutationLow:      "task",
	WarnEvidenceMutationNotRun:   "task",
}

// WarnStage returns the stage a code is recorded against, and whether the
// code is declared.
func WarnStage(code WarnCode) (string, bool) {
	s, ok := warnStages[code]
	return s, ok
}
