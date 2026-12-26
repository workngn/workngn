package codex

// quiet are the messages of version 0.180.0 that need nothing from us. Its public source names them. Without this
// list, every run would say that Codex sent something new.
var quiet = []string{
	"account/gatewayOAuth/changed", "account/login/completed", "account/rateLimits/updated",
	"app/list/updated", "configWarning", "deprecationNotice", "guardianWarning", "hook/completed",
	"hook/started", "item/agentMessage/delta", "item/autoApprovalReview/completed",
	"item/autoApprovalReview/started", "item/commandExecution/outputDelta",
	"item/commandExecution/terminalInteraction", "item/fileChange/outputDelta", "item/fileChange/patchUpdated",
	"item/mcpToolCall/progress", "item/plan/delta", "item/reasoning/summaryPartAdded",
	"item/reasoning/summaryTextDelta", "item/reasoning/textDelta", "mcpServer/event/stream/notification",
	"mcpServer/oauthLogin/completed", "mcpServer/startupStatus/updated", "model/safetyBuffering/updated",
	"model/verification", "modelProvider/authRecoveryCompleted", "modelProvider/authRecoveryStarted",
	"rawResponse/completed", "rawResponseItem/completed", "remoteControl/status/changed",
	"serverRequest/resolved", "skills/changed", "thread/archived", "thread/attachment/updated",
	"thread/closed", "thread/compacted", "thread/deleted", "thread/environment/connected",
	"thread/environment/disconnected", "thread/goal/cleared", "thread/goal/updated", "thread/name/updated",
	"thread/prediction/updated", "thread/project/updated", "thread/queue/changed", "thread/readState/changed",
	"thread/reverted", "thread/sample/textDelta", "thread/section/changed", "thread/settings/updated",
	"thread/started", "thread/status/changed", "thread/unarchived", "turn/diff/updated",
	"turn/moderationMetadata", "turn/plan/updated", "warning",
}
