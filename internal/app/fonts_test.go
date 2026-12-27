package app_test

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

// The lines are "<spacing>\t<families>", as fc-list is asked to print them.
func TestParseFonts(t *testing.T) {
	t.Parallel()
	in := "100\tHack\n" +
		"90\tDual Spaced\n" +
		"110\tCharacter Cells\n" +
		"0\tProportional Zero\n" +
		"\tMonotype Corsiva\n" +
		"100\tJetBrainsMono Nerd Font\n" +
		"\tJetBrainsMono Nerd Font Propo\n" +
		"89\tNot Quite\n" +
		"100\tFirst Name,Second Name\n" +
		"100\t  Padded Name  ,Other\n" +
		"a line without a tab\n" +
		"wide\tBad Spacing\n" +
		"100\t\n" +
		"100\t ,Only A Second Name\n" +
		"\n" +
		"100\tLast Without Newline"
	want := []string{"Hack", "Dual Spaced", "Character Cells", "JetBrainsMono Nerd Font", "First Name", "Padded Name",
		"Last Without Newline"}
	if got := app.ParseFonts([]byte(in)); !slices.Equal(got, want) {
		t.Errorf("ParseFonts = %q\nwant %q", got, want)
	}
	if got := app.ParseFonts(nil); len(got) != 0 {
		t.Errorf("ParseFonts(nothing) = %q", got)
	}
}

func fontsOf(t *testing.T, list func() ([]string, error)) ([]string, error) {
	t.Helper()
	return newFixture(t, func(o *app.Options) { o.Fonts = list }).svc.Fonts()
}

func TestFonts(t *testing.T) {
	t.Parallel()

	// never nil: the page gets [] and not null
	for name, list := range map[string]func() ([]string, error){
		"no list on this platform": nil,
		"nothing installed":        func() ([]string, error) { return nil, nil },
		"nothing usable":           func() ([]string, error) { return []string{"a;b", ""}, nil },
	} {
		if got, err := fontsOf(t, list); err != nil || got == nil || len(got) != 0 {
			t.Errorf("%s: Fonts = %#v, %v", name, got, err)
		}
	}

	got, err := fontsOf(t, func() ([]string, error) { return []string{"Hack"}, errors.New("fc-list broke") })
	wantCode(t, err, app.CodeIO)
	if got != nil {
		t.Errorf("Fonts with an error = %q", got)
	}

	got, err = fontsOf(t, func() ([]string, error) {
		return []string{"gamma", "alpha", "Beta", `bad"name`, " padded", "x;y", "Alpha", "gamma", "", "Zed (TTF)"}, nil
	})
	check(t, err)
	if want := []string{"Alpha", "alpha", "Beta", "gamma", "Zed (TTF)"}; !slices.Equal(got, want) {
		t.Errorf("Fonts = %q, want %q", got, want)
	}

	var many, first []string
	for i := 599; i >= 0; i-- {
		many = append(many, fmt.Sprintf("Font %03d", i))
	}
	for i := range 500 {
		first = append(first, fmt.Sprintf("Font %03d", i))
	}
	got, err = fontsOf(t, func() ([]string, error) { return many, nil })
	check(t, err)
	if !slices.Equal(got, first) {
		t.Errorf("Fonts keeps %d names, want the first 500", len(got))
	}
}

// Not parallel: sets PATH. The fake fc-list uses shell built-ins only.
func TestInstalledFonts(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)

	got, err := app.InstalledFonts()
	if got != nil || err != nil {
		t.Errorf("without fc-list: %q, %v; want nil, nil", got, err)
	}

	script := func(body string) {
		t.Helper()
		check(t, os.WriteFile(bin+"/fc-list", []byte("#!/bin/sh\n"+body), 0o700))
	}
	script(`format=$(printf '%%{spacing}\t%%{family}\n.')
if [ "$#" != 3 ] || [ "$1" != ":lang=en" ] || [ "$2" != "--format" ] || [ "$3" != "${format%.}" ]; then
	echo "unexpected arguments: $*" >&2
	exit 2
fi
printf '100\tFake Mono\n\tFake Sans\n100\tFake Code,Alias\n'
`)
	got, err = app.InstalledFonts()
	if want := []string{"Fake Mono", "Fake Code"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("InstalledFonts = %q, %v; want %q", got, err, want)
	}

	script("printf '100\\tPartial\\n'\nexit 1\n")
	if got, err := app.InstalledFonts(); err == nil {
		t.Errorf("a failed fc-list gave %q and no error", got)
	}

	// one that hangs is stopped after 3 s
	script("exec /bin/sleep 20\n")
	start := time.Now()
	if _, err := app.InstalledFonts(); err == nil || time.Since(start) > 10*time.Second {
		t.Errorf("a hanging fc-list: %v after %s", err, time.Since(start))
	}

	// endless output: 1 MiB of it is read, then fc-list is stopped
	name := strings.Repeat("E", 1000)
	line := len("100\t\n") + len(name)
	script("while :; do printf '100\\t" + name + "\\n'; done\n")
	start = time.Now()
	got, err = app.InstalledFonts()
	if took := time.Since(start); err != nil || took > 2500*time.Millisecond {
		t.Errorf("an endless fc-list: %v after %s, want it stopped at the cap", err, took)
	}
	if len(got) == 0 || len(got) > (1<<20)/line || slices.ContainsFunc(got, func(s string) bool { return s != name }) {
		t.Errorf("an endless fc-list gave %d names, want at most %d whole ones", len(got), (1<<20)/line)
	}

	// a child that keeps the pipe open does not keep the call waiting
	pid := bin + "/child.pid"
	script("/bin/sleep 8 &\necho $! > '" + pid + "'\n")
	t.Cleanup(func() { // the child started here
		if n, err := strconv.Atoi(strings.TrimSpace(string(read(t, pid)))); err == nil {
			if p, err := os.FindProcess(n); err == nil {
				p.Kill()
			}
		}
	})
	start = time.Now()
	app.InstalledFonts()
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("with the pipe held open: returned after %s", took)
	}
}
