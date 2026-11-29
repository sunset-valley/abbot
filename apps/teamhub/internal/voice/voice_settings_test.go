package voice

import "testing"

func TestEvaluateSpeechResolution(t *testing.T) {
	t.Run("soniox configured resolves to cloud", func(t *testing.T) {
		res := evaluateSpeechResolution(defaultVoiceSettings(), true)
		if res.ActiveSpeechProvider != "cloud" || res.Dispatch == nil || res.Dispatch.Provider != "cloud" {
			t.Fatalf("resolution = %+v", res)
		}
	})
	t.Run("no soniox key leaves no transcription", func(t *testing.T) {
		res := evaluateSpeechResolution(defaultVoiceSettings(), false)
		if res.ActiveSpeechProvider != "none" || res.Dispatch != nil {
			t.Fatalf("resolution = %+v", res)
		}
	})
	t.Run("language reaches the dispatch", func(t *testing.T) {
		settings := defaultVoiceSettings()
		settings.Language = "ja"
		res := evaluateSpeechResolution(settings, true)
		if res.Dispatch == nil || res.Dispatch.Language != "ja" {
			t.Fatalf("resolution = %+v", res)
		}
	})
}

func TestNormalizeSpeechProviderMapsLegacyLocalToAuto(t *testing.T) {
	if got := normalizeSpeechProvider("local"); got != SpeechProviderAuto {
		t.Fatalf("normalizeSpeechProvider(local) = %q", got)
	}
	if got := normalizeSpeechProvider(SpeechProviderCloud); got != SpeechProviderCloud {
		t.Fatalf("normalizeSpeechProvider(cloud) = %q", got)
	}
}
