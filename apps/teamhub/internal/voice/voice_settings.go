package voice

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/simplexai-labs/linger/apps/teamhub/internal/store"
	"github.com/simplexai-labs/linger/apps/teamhub/internal/voicemedia"
)

const (
	// SpeechProviderAuto uses cloud Soniox when it is configured.
	SpeechProviderAuto = "auto"
	// SpeechProviderCloud requires cloud Soniox transcription.
	SpeechProviderCloud = "cloud"
	// speechProviderLegacyLocal is a value saved while local speech existed;
	// it reads and writes as auto so it never leaves the caller without
	// transcription.
	speechProviderLegacyLocal = "local"

	// DefaultVoiceLanguage auto-detects spoken language.
	DefaultVoiceLanguage = "auto"
)

var (
	// ErrInvalidVoiceSettings reports an invalid voice settings request field.
	ErrInvalidVoiceSettings = errors.New("voice settings are invalid")

	voiceLanguagePattern = regexp.MustCompile(`^(auto|[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8})*)$`)
)

// Settings holds per-account, per-tenant voice transcription preferences.
type Settings struct {
	SpeechProvider string
	Language       string
	// SilenceTimeoutSeconds is enforced client-side by the Web dictation
	// client; 0 disables auto-stop.
	SilenceTimeoutSeconds int
	UpdatedAt             *time.Time
}

// SettingsUpdate describes fields to change on Settings; nil leaves a field
// unchanged.
type SettingsUpdate struct {
	SpeechProvider        *string
	Language              *string
	SilenceTimeoutSeconds *int
}

// SpeechResolution is the effective transcription backend for one Human Actor
// in one Tenant at a point in time.
type SpeechResolution struct {
	Settings             Settings
	ActiveSpeechProvider string
	Dispatch             *voicemedia.SpeechDispatchConfig
}

func defaultVoiceSettings() Settings {
	return Settings{
		SpeechProvider: SpeechProviderAuto,
		Language:       DefaultVoiceLanguage,
	}
}

func normalizeSpeechProvider(provider string) string {
	if provider == speechProviderLegacyLocal {
		return SpeechProviderAuto
	}
	return provider
}

func settingsFromRow(speechProvider, language string, silenceTimeoutSeconds int32, updatedAt pgtype.Timestamptz) Settings {
	settings := Settings{
		SpeechProvider:        normalizeSpeechProvider(speechProvider),
		Language:              language,
		SilenceTimeoutSeconds: int(silenceTimeoutSeconds),
	}
	if updatedAt.Valid {
		t := updatedAt.Time.UTC()
		settings.UpdatedAt = &t
	}
	return settings
}

// VoiceSettings reads the caller's voice settings in tenantID, returning defaults
// when no row has been saved yet.
func (s *Service) VoiceSettings(ctx context.Context, accountID, tenantID string) (Settings, error) {
	row, err := s.queries.GetVoiceSettings(ctx, store.GetVoiceSettingsParams{
		AccountID: accountID,
		TenantID:  tenantID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return defaultVoiceSettings(), nil
	}
	if err != nil {
		return Settings{}, err
	}
	return settingsFromRow(row.SpeechProvider, row.Language, row.SilenceTimeoutSeconds, row.UpdatedAt), nil
}

// UpdateVoiceSettings validates and saves the caller's voice settings in tenantID.
func (s *Service) UpdateVoiceSettings(ctx context.Context, accountID, tenantID string, update SettingsUpdate) (Settings, error) {
	current, err := s.VoiceSettings(ctx, accountID, tenantID)
	if err != nil {
		return Settings{}, err
	}
	if update.SpeechProvider != nil {
		provider := normalizeSpeechProvider(strings.TrimSpace(*update.SpeechProvider))
		if provider != SpeechProviderAuto && provider != SpeechProviderCloud {
			return Settings{}, ErrInvalidVoiceSettings
		}
		current.SpeechProvider = provider
	}
	if update.Language != nil {
		lang := strings.TrimSpace(*update.Language)
		if len(lang) > 32 || !voiceLanguagePattern.MatchString(lang) {
			return Settings{}, ErrInvalidVoiceSettings
		}
		current.Language = lang
	}
	if update.SilenceTimeoutSeconds != nil {
		if *update.SilenceTimeoutSeconds < 0 || *update.SilenceTimeoutSeconds > 300 {
			return Settings{}, ErrInvalidVoiceSettings
		}
		current.SilenceTimeoutSeconds = *update.SilenceTimeoutSeconds
	}

	row, err := s.queries.UpsertVoiceSettings(ctx, store.UpsertVoiceSettingsParams{
		AccountID:             accountID,
		TenantID:              tenantID,
		SpeechProvider:        current.SpeechProvider,
		Language:              current.Language,
		SilenceTimeoutSeconds: int32(current.SilenceTimeoutSeconds),
	})
	if err != nil {
		return Settings{}, err
	}
	return settingsFromRow(row.SpeechProvider, row.Language, row.SilenceTimeoutSeconds, row.UpdatedAt), nil
}

// ResolveSpeechState computes which transcription backend (cloud or none) is
// active for the caller.
func (s *Service) ResolveSpeechState(ctx context.Context, accountID, tenantID string, sonioxConfigured bool) (SpeechResolution, error) {
	settings, err := s.VoiceSettings(ctx, accountID, tenantID)
	if err != nil {
		return SpeechResolution{}, err
	}
	return evaluateSpeechResolution(settings, sonioxConfigured), nil
}

// RoomAccountContext resolves the Tenant and Human Actor ID for an authorized Room.
func (s *Service) RoomAccountContext(ctx context.Context, accountID, roomID string) (tenantID, actorID string, err error) {
	row, err := s.queries.GetRoomForAccount(ctx, store.GetRoomForAccountParams{
		ID:        roomID,
		AccountID: pgtype.Text{String: accountID, Valid: true},
	})
	if err != nil {
		return "", "", err
	}
	policy, err := s.queries.GetVoiceMediaPolicyForAccount(ctx, store.GetVoiceMediaPolicyForAccountParams{
		AccountID:     accountID,
		TenantID:      row.TenantID,
		AuthSessionID: "",
	})
	if err != nil {
		return "", "", err
	}
	return row.TenantID, policy.ActorID, nil
}

func evaluateSpeechResolution(settings Settings, sonioxConfigured bool) SpeechResolution {
	res := SpeechResolution{Settings: settings, ActiveSpeechProvider: "none"}
	if sonioxConfigured {
		res.ActiveSpeechProvider = "cloud"
		res.Dispatch = &voicemedia.SpeechDispatchConfig{
			Provider: "cloud",
			Language: settings.Language,
		}
	}
	return res
}
