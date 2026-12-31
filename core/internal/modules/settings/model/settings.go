package model

const (
	SettingContactNameMode    = "contact_name_mode"
	NameModeProfile           = "profile"
	NameModeSaved             = "saved"
	SettingMuseCustomIdentity = "muse_custom_identity"
	SettingMuseAnimateAvatar  = "muse_animate_avatar"
)

// ManagedKeys are the only keys the settings API may read/write.
var ManagedKeys = []string{
	"gemini_api_key",
	"ai_provider",
	"ai_base_url",
	"ai_api_key",
	"ai_model",
	"ai_server_url",
	"call_tts_provider",
	"call_tts_default_voice",
	"call_tts_fish_audio_key",
	"call_tts_fish_audio_model",
	"call_tts_fish_audio_voice_id",
	"read_receipts",
	SettingContactNameMode,
	SettingMuseCustomIdentity,
	SettingMuseAnimateAvatar,
}

// SecretKeys are masked in API responses so raw secrets never leak.
var SecretKeys = map[string]bool{
	"gemini_api_key":          true,
	"ai_api_key":              true,
	"call_tts_fish_audio_key": true,
}
