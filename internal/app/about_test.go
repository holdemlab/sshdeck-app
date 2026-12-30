package app_test

// The version, developer and project address of the About section, opening that
// address, and telling the program which language the page speaks.

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

const projectURL = "https://github.com/holdemlab/sshdeck-app"

func TestAboutConstants(t *testing.T) {
	t.Parallel()
	if app.Version != "0.1.0" || app.Developer != "holdemlab" || app.ProjectURL != projectURL {
		t.Errorf("Version %q, Developer %q, ProjectURL %q", app.Version, app.Developer, app.ProjectURL)
	}
}

func TestBootTellsWhoMadeTheApp(t *testing.T) {
	t.Parallel()
	b := must(newFixture(t).svc.Boot("en"))(t)
	if b.Version != "0.1.0" || b.Developer != "holdemlab" || b.ProjectURL != projectURL {
		t.Errorf("Boot: version %q, developer %q, projectUrl %q", b.Version, b.Developer, b.ProjectURL)
	}
}

// The keys of Boot, in the order of the wire format.
func TestBootKeyOrder(t *testing.T) {
	t.Parallel()
	raw, err := json.Marshal(app.Boot{})
	check(t, err)
	dec := json.NewDecoder(bytes.NewReader(raw))
	_, err = dec.Token() // {
	check(t, err)
	var keys []string
	for dec.More() {
		key, err := dec.Token()
		check(t, err)
		keys = append(keys, key.(string))
		var value json.RawMessage
		check(t, dec.Decode(&value))
	}
	want := []string{"platform", "version", "developer", "projectUrl", "settings", "language", "tree", "sessions",
		"localShell", "canPickFile", "canPickFolder", "canUpdate", "importOffer", "warnings", "defaults"}
	if !slices.Equal(keys, want) {
		t.Errorf("keys = %v\nwant   %v", keys, want)
	}
}

func TestOpenProject(t *testing.T) {
	t.Parallel()
	t.Run("without an opener", func(t *testing.T) {
		t.Parallel()
		wantCode(t, newFixture(t).svc.OpenProject(), app.CodeUnsupported)
	})
	t.Run("opens the project address and nothing else, once", func(t *testing.T) {
		t.Parallel()
		var got []string
		f := newFixture(t, func(o *app.Options) {
			o.OpenURL = func(url string) error { got = append(got, url); return nil }
		})
		if len(got) != 0 {
			t.Fatalf("opened before anyone asked: %q", got)
		}
		check(t, f.svc.OpenProject())
		if !slices.Equal(got, []string{projectURL}) {
			t.Errorf("opened %q", got)
		}
	})
	t.Run("a failing opener", func(t *testing.T) {
		t.Parallel()
		cause := errors.New("no browser")
		calls := 0
		f := newFixture(t, func(o *app.Options) {
			o.OpenURL = func(string) error { calls++; return cause }
		})
		err := f.svc.OpenProject()
		wantCode(t, err, app.CodeIO)
		if !errors.Is(err, cause) || calls != 1 {
			t.Errorf("err = %v after %d calls, want one call and its error wrapped", err, calls)
		}
	})
	// An opener may take long or come back into the service.
	t.Run("holds no lock while opening", func(t *testing.T) {
		t.Parallel()
		var svc *app.Service
		f := newFixture(t, func(o *app.Options) {
			o.OpenURL = func(string) error {
				if _, err := svc.Boot("en"); err != nil {
					return err
				}
				_, err := svc.SaveSettings(app.Settings{}, "en") // refused, after validation
				if err == nil {
					return errors.New("empty settings were saved")
				}
				return svc.ForgetSecrets()
			}
		})
		svc = f.svc
		within(t, waitFor, "OpenProject", func() {
			if err := svc.OpenProject(); err != nil {
				t.Errorf("OpenProject: %v", err)
			}
		})
	})
}

// told records what OnLanguage was called with. The calls are synchronous, so
// nothing has to be waited for.
func told(got *[]string) func(*app.Options) {
	return func(o *app.Options) {
		o.OnLanguage = func(lang string) { *got = append(*got, lang) }
	}
}

// Not parallel: Boot and SaveSettings set the language of the process.
func TestOnLanguage(t *testing.T) {
	var got []string
	f := newFixture(t, told(&got))
	expect := func(what string, want ...string) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Errorf("%s: told %q, want %q", what, got, want)
		}
		got = nil
	}

	b := must(f.svc.Boot("uk-UA"))(t)
	if b.Language != "uk" {
		t.Fatalf("language = %q", b.Language)
	}
	expect("Boot with auto and uk-UA", "uk")
	must(f.svc.Boot("de-DE"))(t)
	expect("Boot with auto and de-DE", "en")

	v := b.Settings
	v.Language = "en"
	if st := must(f.svc.SaveSettings(v, "uk-UA"))(t); st.Language != "en" {
		t.Fatalf("language = %q", st.Language)
	}
	expect("saving en", "en")
	v.Language = "uk"
	must(f.svc.SaveSettings(v, "en-US"))(t)
	expect("saving uk", "uk")
	v.Language = "auto"
	must(f.svc.SaveSettings(v, "uk"))(t)
	expect("saving auto with uk", "uk")

	v.Language, v.FontSize = "en", -1
	_, err := f.svc.SaveSettings(v, "en-US")
	wantCode(t, err, app.CodeInvalid)
	expect("a refused save")
}

// The callback may come back into the service: no lock is held. Not parallel:
// see TestOnLanguage.
func TestOnLanguageHoldsNoLock(t *testing.T) {
	var svc *app.Service
	nested, inside := 0, false
	f := newFixture(t, func(o *app.Options) {
		o.OnLanguage = func(string) {
			if inside {
				return
			}
			inside = true
			defer func() { inside = false }()
			if _, err := svc.Boot("en"); err != nil {
				t.Errorf("Boot from OnLanguage: %v", err)
			}
			nested++
		}
	})
	svc = f.svc
	within(t, waitFor, "Boot and SaveSettings", func() {
		b, err := svc.Boot("en")
		if err != nil {
			t.Errorf("Boot: %v", err)
			return
		}
		if _, err := svc.SaveSettings(b.Settings, "en"); err != nil {
			t.Errorf("SaveSettings: %v", err)
		}
	})
	if nested != 2 {
		t.Errorf("OnLanguage ran %d times, want 2", nested)
	}
}
