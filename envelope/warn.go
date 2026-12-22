package envelope

// WarnCode identifies one warning cause. It is an open set: a decoder must
// accept a code it has no constant for.
type WarnCode string

// The warning codes the commands raise.
const (
	WarnInputTruncated           WarnCode = "input_truncated"
	WarnInputLooksLikePath       WarnCode = "input_looks_like_path"
	WarnCommentsUnreadable       WarnCode = "comments_unreadable"
	WarnCommentsTruncated        WarnCode = "comments_truncated"
	WarnPRDStatusDraft           WarnCode = "prd_status_draft"
	WarnPRDSpecRefUnknown        WarnCode = "prd_spec_ref_unknown"
	WarnPRDSplitSuggested        WarnCode = "prd_split_suggested"
	WarnPRDSplitIncomplete       WarnCode = "prd_split_incomplete"
	WarnEffortClamped            WarnCode = "effort_clamped"
	WarnCodeSearchUnavailable    WarnCode = "code_search_unavailable"
	WarnSpecsDirUnreadable       WarnCode = "specs_dir_unreadable"
	WarnProjectLanguageUnknown   WarnCode = "project_language_unknown"
	WarnSteeringMalformed        WarnCode = "steering_malformed"
	WarnNameFlagIgnored          WarnCode = "name_flag_ignored"
	WarnRepoMapBuildFailed       WarnCode = "repo_map_build_failed"
	WarnScopeRenamed             WarnCode = "scope_renamed"
	WarnScopeRenumbered          WarnCode = "scope_renumbered"
	WarnScopeCountMismatch       WarnCode = "scope_count_mismatch"
	WarnRelevantFilesUnavailable WarnCode = "relevant_files_unavailable"
	WarnToolErrors               WarnCode = "tool_errors"
	WarnSplitPlanForeign         WarnCode = "split_plan_foreign"
	WarnSplitPlanUnreadable      WarnCode = "split_plan_unreadable"
	WarnSplitPlanStale           WarnCode = "split_plan_stale"
	WarnSplitPlanUpdateFailed    WarnCode = "split_plan_update_failed"
	WarnSplitPlanNotRemoved      WarnCode = "split_plan_not_removed"
	WarnArchitectureNotWritten   WarnCode = "architecture_not_written"
	WarnActivationFailed         WarnCode = "activation_failed"
	WarnCommentNotPosted         WarnCode = "comment_not_posted"
	WarnOutputNotWritten         WarnCode = "output_not_written"
	WarnPRDReviewIncomplete      WarnCode = "prd_review_incomplete"
	WarnPlanReviewSkipped        WarnCode = "plan_review_skipped"
	WarnPlanReviewIncomplete     WarnCode = "plan_review_incomplete"
	// speca's task form.
	WarnTaskNotReady    WarnCode = "task_not_ready"
	WarnTaskStateForced WarnCode = "task_state_forced"
	// speca's status form.
	WarnTasksOpen             WarnCode = "tasks_open"
	WarnSupersedesNotRecorded WarnCode = "supersedes_not_recorded"
	// speca's gate form.
	WarnGateNotRecorded WarnCode = "gate_not_recorded"
	// speca's verdict, of a package whose tests nothing can run.
	WarnEvidenceCommandMissing WarnCode = "evidence_command_missing"
	// speca's evidence form and the close of a task on evidence.
	WarnEvidenceLogNotWritten WarnCode = "evidence_log_not_written"
	// speca's evidence form, of a failing run whose patch is too large to keep.
	WarnEvidenceRedNotStored WarnCode = "evidence_red_not_stored"
	// speca's close of a task on evidence.
	WarnEvidenceNoRed           WarnCode = "evidence_no_red"
	WarnEvidenceTestChanged     WarnCode = "evidence_test_changed"
	WarnEvidenceFilesUnnamed    WarnCode = "evidence_files_unnamed"
	WarnEvidenceTouchesUnhashed WarnCode = "evidence_touches_unhashed"
	WarnEvidenceNoTree          WarnCode = "evidence_no_tree"
	WarnTaskEvidenceForced      WarnCode = "task_evidence_forced"
	// The mutation run of a close: its tests killed few of the mutants of
	// the task's change, or no measure was taken.
	WarnEvidenceMutationLow    WarnCode = "evidence_mutation_low"
	WarnEvidenceMutationNotRun WarnCode = "evidence_mutation_not_run"
	// specr's codes.
	WarnSpecInvalid   WarnCode = "spec_invalid"
	WarnSectionAbsent WarnCode = "section_absent"
	WarnOverBudget    WarnCode = "over_budget"
)
