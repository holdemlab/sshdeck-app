package app

// A found file opens in an editor of its own machine, in a session of its own
// that shares the connection of the tab.

import (
	"context"
	"errors"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/holdemlab/sshdeck-core/session"
)

// editorScript prints the editor for the file, both read from standard input:
// the path, then the editor of the settings. Status 3 is a file that ls does
// not find, 4 a folder, 5 a file that cannot be read, 6 no editor and 7 an
// editor that is not installed.
//
// The login files are read once, under a timeout without --foreground, which
// ends what they started too.
const editorScript = `IFS= read -r f || exit 2; IFS= read -r e || exit 2; ` +
	`ls -d "$f" >/dev/null || exit 3; if [ -d "$f" ]; then exit 4; fi; [ -r "$f" ] || exit 5; ` +
	`[ -n "$e" ] || e=$VISUAL; [ -n "$e" ] || e=$EDITOR; ` +
	`if [ -z "$e" ]; then t=; timeout 5 sh -c : >/dev/null 2>&1 && t="timeout 5"; ` +
	`e=$($t ${SHELL:-sh} -l -c "echo _sshdeck_; printenv VISUAL || printenv EDITOR" 2>/dev/null </dev/null | ` +
	`while IFS= read -r l; do if [ "$l" = _sshdeck_ ]; then IFS= read -r l; printf "%s" "$l"; fi; done); fi; ` +
	`for k in sensible-editor nano vim vi; do [ -n "$e" ] || if command -v $k >/dev/null 2>&1; then e=$k; fi; done; ` +
	`[ -n "$e" ] || exit 6; set -f; set -- $e; command -v "$1" >/dev/null 2>&1 || exit 7; ` +
	`echo; echo ` + findSign + `; printf "%s" "$e"; echo`

// unsafeInQuotes is what a word cannot hold between the quotes of every login
// shell.
func unsafeInQuotes(r rune) bool { return unicode.IsControl(r) || strings.ContainsRune(`'\!`, r) }

// editorArgv is the words that open file at line, 0 for none, in editor.
func editorArgv(editor, file string, line int) ([]string, error) {
	words := strings.Fields(editor)
	if len(words) == 0 || slices.ContainsFunc(words, func(w string) bool { return strings.ContainsFunc(w, unsafeInQuotes) }) {
		return nil, errf(CodeUnsupported, "the editor command of that machine cannot be passed on safely")
	}
	if line > 0 {
		switch path.Base(words[0]) {
		case "vi", "view": // busybox takes "+7" for the name of a file
			words = append(words, "-c", strconv.Itoa(line))
		case "vim", "nvim", "nano", "pico", "emacs", "emacsclient", "micro", "mcedit", "kak", "joe", "ne", "sensible-editor":
			words = append(words, "+"+strconv.Itoa(line))
		case "hx", "helix":
			file += ":" + strconv.Itoa(line)
		}
	}
	return append(words, file), nil
}

// OpenEditor opens a file of the session's machine at line, 0 for none, in the
// editor of that machine. The new session belongs to the given one.
func (s *Service) OpenEditor(id uint64, file string, line, cols, rows int) (SessionInfo, error) {
	var none SessionInfo
	switch {
	case !utf8.ValidString(file) || strings.ContainsRune(file, utf8.RuneError):
		return none, invalidField("path", "the name is not UTF-8")
	case !strings.HasPrefix(file, "/") || len(file) > MaxFindPath || strings.ContainsFunc(file, unicode.IsControl):
		return none, invalidField("path", "must be a full path without control characters")
	case strings.ContainsFunc(file, unsafeInQuotes):
		return none, invalidField("path", `a name with ' \ or ! cannot be opened from here`)
	case line < 0:
		return none, invalidField("line", "must not be negative")
	}
	// the place of a search: closing the tab or CancelFindFiles ends this too
	user, local, release, err := s.claimFind(id)
	if err != nil {
		return none, err
	}
	defer release()
	ctx, stop := context.WithTimeout(user, ListTimeout)
	defer stop()

	var editor string
	var signed bool
	out := &lineWriter{read: func(l string) bool {
		if signed {
			editor = l
			return false
		}
		signed = l == findSign
		return true
	}}
	var errOut tail
	input := []byte(file + "\n" + s.currentSettings().Editor + "\n")
	status, err := s.runScript(ctx, session.ID(id), local, editorScript, input, out, &errOut)
	switch {
	case user.Err() != nil:
		return none, errf(CodeCanceled, "opening the editor was stopped")
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return none, errf(CodeIO, "looking for the editor took more than 10 seconds")
	case err != nil:
		return none, err
	case status == 3 && errOut.lastLine() != "":
		return none, errf(CodeIO, "%s", errOut.lastLine())
	case status == 4:
		return none, errf(CodeIO, "this is a folder")
	case status == 5:
		return none, errf(CodeIO, "the file cannot be read by this account")
	case status == 6:
		return none, errf(CodeUnsupported, "no editor found: set EDITOR on that machine or the editor in the settings of sshdeck")
	case status == 7:
		return none, errf(CodeUnsupported, "the editor of that machine is not installed there")
	case status != 0:
		return none, errf(CodeIO, "the editor could not be looked for")
	}
	words, err := editorArgv(editor, file, line)
	if err != nil {
		return none, err
	}

	s.sessMu.Lock()
	defer s.sessMu.Unlock()
	parent := s.meta[session.ID(id)]
	if parent == nil || user.Err() != nil {
		return none, errf(CodeCanceled, "opening the editor was stopped")
	}
	m := &meta{name: path.Base(file), color: parent.color, parent: session.ID(id)}
	child, err := s.mgr.OpenBeside(session.ID(id), session.Beside{
		Name: m.name, Command: "'" + strings.Join(words, "' '") + "'", Cols: cols, Rows: rows,
	}, nil)
	if err != nil {
		return none, coreError(err, CodeInternal)
	}
	s.meta[child] = m
	i, err := s.mgr.Info(child)
	if err != nil {
		return none, coreError(err, CodeInternal)
	}
	return m.info(i), nil
}

// closeEditors closes and forgets the editors of a session.
func (s *Service) closeEditors(id session.ID) {
	var ids []session.ID
	s.sessMu.Lock()
	for child, m := range s.meta {
		if m.parent == id {
			m.retire()
			delete(s.meta, child)
			ids = append(ids, child)
		}
	}
	s.sessMu.Unlock()
	for _, child := range ids {
		_ = s.mgr.Remove(child) // forgotten here already
	}
}
