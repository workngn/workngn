package claude

import "slices"

// The messages that need nothing from us, as the public documentation of the Agent SDK names them. Without these
// lists, every run would say that Claude Code sent something new.
var (
	quiet = []string{"auth_status", "conversation_reset", "prompt_suggestion", "rate_limit_event", "stream_event", "tool_progress",
		"tool_use_summary"}
	quietOfSystem = []string{"api_retry", "background_tasks_changed", "commands_changed", "compact_boundary", "control_request_progress",
		"files_persisted", "hook_progress", "hook_response", "hook_started", "informational", "local_command_output",
		"model_refusal_fallback", "model_refusal_no_fallback", "permission_denied", "plugin_install", "session_state_changed",
		"session_writes_lost", "status", "task_notification", "task_progress", "task_started", "task_updated", "thinking_tokens",
		"worker_shutting_down"}
)

func (m message) isQuiet() bool {
	return slices.Contains(quiet, m.Type) || m.Type == "system" && slices.Contains(quietOfSystem, m.Subtype)
}
