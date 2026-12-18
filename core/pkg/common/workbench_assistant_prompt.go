package common

// WorkbenchAssistantPrompt describes profile-level instructions before turn-specific context.
type WorkbenchAssistantPrompt struct {
	Version          string `json:"version"`
	SettingsRevision int64  `json:"settings_revision"`
	EffectivePrompt  string `json:"effective_prompt"`
}
