package service_test

import (
	"context"
	"testing"

	chatsvc "wa-bot/internal/modules/chat/service"
	settingsmodel "wa-bot/internal/modules/settings/model"
)

type fakeModeSettings struct{ mode string }

func (f fakeModeSettings) Get(_ context.Context, key string) (string, error) {
	if key == settingsmodel.SettingContactNameMode {
		return f.mode, nil
	}
	return "", nil
}
func (f fakeModeSettings) Set(context.Context, string, string) error { return nil }
func (f fakeModeSettings) List(context.Context) (map[string]string, error) {
	return map[string]string{settingsmodel.SettingContactNameMode: f.mode}, nil
}
func (f fakeModeSettings) Delete(context.Context, string) error { return nil }

func TestNameResolverModes(t *testing.T) {
	profile := chatsvc.NewNameService(nil, nil, nil, fakeModeSettings{mode: settingsmodel.NameModeProfile}).NewResolver()
	saved := chatsvc.NewNameService(nil, nil, nil, fakeModeSettings{mode: settingsmodel.NameModeSaved}).NewResolver()

	if got := profile.Resolve("628111@s.whatsapp.net", "Budi"); got != "Budi" {
		t.Fatalf("profile mode = %q, want Budi", got)
	}
	if got := saved.Resolve("628111@s.whatsapp.net", "Budi"); got != "+628111" {
		t.Fatalf("saved mode = %q, want +628111", got)
	}
	if got := saved.Resolve("2426@lid", "Budi"); got != "Budi" {
		t.Fatalf("saved mode for an unmapped LID = %q, want Budi", got)
	}
	if got := saved.Resolve("123@g.us", "Team"); got != "Team" {
		t.Fatalf("group = %q", got)
	}
	if got := profile.Resolve("628111@s.whatsapp.net", "628111"); got != "+628111" {
		t.Fatalf("number-only stored name = %q, want +628111", got)
	}
}
