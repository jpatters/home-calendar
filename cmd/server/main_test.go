package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jpatters/home-calendar/internal/voices"
)

func TestStartupFailsOnACorruptSecretsFile(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("GOOGLE_SERVICE_ACCOUNT_JSON", "")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "secrets.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := openStores(filepath.Join(dir, "config.json")); err == nil {
		t.Errorf("openStores err = nil, want startup to stop on a corrupt secrets file")
	}
}

func TestStartupOpensConfigSecretsMemoriesAndVoicesTogether(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("GOOGLE_SERVICE_ACCOUNT_JSON", "")
	dir := t.TempDir()

	st, err := openStores(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatalf("openStores: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "secrets.json")); err != nil {
		t.Errorf("secrets.json not created beside config.json: %v", err)
	}
	if _, err := st.memories.Add("A fact."); err != nil {
		t.Fatalf("Add memory: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "memories.json")); err != nil {
		t.Errorf("memories.json not saved beside config.json: %v", err)
	}
	if _, err := st.voices.Identify(voices.Heard{Embedding: []float32{1, 0}, Seconds: 2}); err != nil {
		t.Fatalf("Identify: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "voices.json")); err != nil {
		t.Errorf("voices.json not saved beside config.json: %v", err)
	}
}

func TestStartupFailsOnACorruptMemoriesFile(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("GOOGLE_SERVICE_ACCOUNT_JSON", "")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "memories.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := openStores(filepath.Join(dir, "config.json")); err == nil {
		t.Errorf("openStores err = nil, want startup to stop on a corrupt memories file")
	}
}

// os.Getenv reports an unset TZ as "", and compose passes TZ="" when .env
// has none; Go treats both as UTC.
func TestZoneFallsBackToTheWeatherLocationWhenTZIsEmpty(t *testing.T) {
	if loc := zoneFallback("", "America/Halifax"); loc == nil || loc.String() != "America/Halifax" {
		t.Errorf("zoneFallback = %v, want America/Halifax", loc)
	}
}

func TestZoneKeepsAnExplicitTZ(t *testing.T) {
	if loc := zoneFallback("America/Toronto", "America/Halifax"); loc != nil {
		t.Errorf("zoneFallback = %v, want nil so TZ is honoured", loc)
	}
}

func TestZoneKeepsTheDefaultWithoutAUsableWeatherZone(t *testing.T) {
	for _, weatherTZ := range []string{"", "auto", "Not/AZone"} {
		if loc := zoneFallback("", weatherTZ); loc != nil {
			t.Errorf("zoneFallback(weather %q) = %v, want nil", weatherTZ, loc)
		}
	}
}

func TestStartupFailsOnACorruptVoicesFile(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("GOOGLE_SERVICE_ACCOUNT_JSON", "")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "voices.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := openStores(filepath.Join(dir, "config.json")); err == nil {
		t.Errorf("openStores err = nil, want startup to stop on a corrupt voices file")
	}
}

func TestStartupOpensTheHobbiesBesideTheConfig(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("GOOGLE_SERVICE_ACCOUNT_JSON", "")
	dir := t.TempDir()

	st, err := openStores(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatalf("openStores: %v", err)
	}
	if err := st.hobbies.MarkFailure(time.Now()); err != nil {
		t.Fatalf("MarkFailure: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "hobbies.json")); err != nil {
		t.Errorf("hobbies.json not saved beside config.json: %v", err)
	}
}

func TestStartupOpensTheDiaryBesideTheConfig(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("GOOGLE_SERVICE_ACCOUNT_JSON", "")
	dir := t.TempDir()

	st, err := openStores(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatalf("openStores: %v", err)
	}
	if err := st.diary.MarkFailure(time.Now()); err != nil {
		t.Fatalf("MarkFailure: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "diary.json")); err != nil {
		t.Errorf("diary.json not saved beside config.json: %v", err)
	}
}

func TestStartupFailsOnACorruptDiaryFile(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("GOOGLE_SERVICE_ACCOUNT_JSON", "")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "diary.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := openStores(filepath.Join(dir, "config.json")); err == nil {
		t.Errorf("openStores err = nil, want startup to stop on a corrupt diary file")
	}
}

func TestStartupOpensTheTimersBesideTheConfig(t *testing.T) {
	dir := t.TempDir()

	st, err := openStores(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatalf("openStores: %v", err)
	}
	if _, err := st.timers.Add("pasta", "", time.Now().Add(time.Minute), time.Now()); err != nil {
		t.Fatalf("Add: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "timers.json")); err != nil {
		t.Errorf("timers.json not saved beside config.json: %v", err)
	}
}

func TestStartupFailsOnACorruptTimersFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "timers.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := openStores(filepath.Join(dir, "config.json")); err == nil {
		t.Errorf("openStores err = nil, want startup to stop on a corrupt timers file")
	}
}

func TestStartupFailsOnACorruptHobbiesFile(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("GOOGLE_SERVICE_ACCOUNT_JSON", "")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "hobbies.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := openStores(filepath.Join(dir, "config.json")); err == nil {
		t.Errorf("openStores err = nil, want startup to stop on a corrupt hobbies file")
	}
}
