package app

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/holdemlab/sshdeck-core/session"
)

const (
	MaxFindResults = 1000 // rows
	MaxFindPath    = 4096 // bytes of one path and of one output line
	MaxFindText    = 512  // bytes of one matching line, with its number
	MaxFindContent = 1024 // bytes of the content field
	MaxFindIgnore  = 32   // entries
	FindTimeout    = 30 * time.Second

	maxFindName   = 255
	maxFindStderr = 4096

	findSign = "=sshdeck-find=" // the script prints it when the search starts
)

// findScript is what every search runs. Standard input holds, a line each: the
// folder, the flags, the expression for the contents, a letter outside ASCII in
// upper and lower case, the ignored names (i) and paths (p) and the name
// pattern (n). The values are only used quoted, behind an operator that takes
// one operand.
//
// Status 3 is a start folder that cannot be searched, 4 a find and 5 a grep
// that cannot do this search, 6 no UTF-8 locale where one is needed. Names with
// a line break are left out first: their second half would pass for another
// path. A line end finishes a line that a login shell left open; then findSign
// says that the search runs. Where there is `timeout`, it ends find and the
// greps it starts a little after FindTimeout even if the server ignores the
// signal of a cancel; --foreground keeps them in the process group that the
// signal goes to, also under a login shell that stays around. The grep for the
// lines goes without: that of musl and busybox systems leaves a process behind
// for a second, here one for every file. With the flag r, plain text, grep
// compares bytes (LC_ALL=C): musl stops at bytes that are not UTF-8. With the
// flag b, names in code pages, everything does, from before the patterns are
// read: the ash of musl cannot match them in another locale.
const findScript = `IFS= read -r d || exit 2; IFS= read -r o || exit 2; ` +
	`case "$o" in *b*) LC_ALL=C; export LC_ALL ;; esac; IFS= read -r c || exit 2; ` +
	`IFS= read -r U || exit 2; IFS= read -r u || exit 2; ` +
	`N=-name; case "$o" in *I*) N=-iname ;; esac; ` +
	`q=; case "$o" in *r*) q="env LC_ALL=C" ;; esac; ` +
	`t=; for k in "timeout --foreground 35" "timeout 35"; do $k sh -c : >/dev/null 2>&1; ` +
	`case $? in 0 | 124) t=$k; break ;; esac; done; ` +
	`set -- -mindepth 1; ` +
	`case "$o" in *R*) ;; *) set -- "$@" -maxdepth 1 ;; esac; ` +
	`NL=$(echo; echo .); NL=${NL%.}; set -- "$@" -name "*$NL*" -prune -o; ` +
	`case "$o" in *h*) set -- "$@" -name ".*" -prune -o ;; esac; ` +
	`s=; while IFS= read -r x; do v=${x#?}; case "$s$x" in ` +
	`i?*) set -- "$@" -type d -name "$v" -prune -o ;; ` +
	`p?*) set -- "$@" -type d -path "$v" -prune -o ;; ` +
	`n?*) s=1; set -- "$@" "(" "$N" "$v" ;; ` +
	`1n?*) set -- "$@" -o "$N" "$v" ;; ` +
	`*) exit 2 ;; esac; done; ` +
	`[ -n "$s" ] || exit 2; set -- "$@" ")"; ` +
	`case "$d" in "~") d=$HOME ;; "~/"*) d=$HOME/${d#??} ;; esac; ` +
	`ls -d "$d/." >/dev/null || exit 3; ` +
	`H=-H; case "$o" in *L*) H=-L ;; esac; ` +
	`case "$o" in *b*) ;; *) if echo "$U" | grep -i -E -e "$u" >/dev/null 2>&1; then :; ` +
	`else l=; for k in C.UTF-8 en_US.UTF-8; do ` +
	`if echo "$U" | LC_ALL=$k grep -i -E -e "$u" >/dev/null 2>&1; then l=$k; break; fi; done; ` +
	`case "$l" in "") case "$o" in *u*) exit 6 ;; esac ;; *) LC_ALL=$l; export LC_ALL ;; esac; fi ;; esac; ` +
	`g=-E; case "$o" in *i*) g="$g -i" ;; esac; case "$o" in *w*) g="$g -w" ;; esac; ` +
	`m=; case "$o" in *1*) m="-m 1" ;; esac; ` +
	`case "$c" in "") set -- "$@" -print ;; ` +
	`*) echo x | $q grep $g $m -e "$c" >/dev/null; [ $? -le 1 ] || exit 5; ` +
	`set -- "$@" -type f -exec $t $q grep -l $g -e "$c" "{}" + ;; esac; ` +
	`find $H /dev/null "$@" >/dev/null || exit 4; ` +
	`echo; echo ` + findSign + `; ` +
	`case "$c" in "") $t find $H "$d" "$@" 2>&1; echo "=$?" ;; ` +
	`*) { $t find $H "$d" "$@" 2>&1; echo "=$?"; } | while IFS= read -r f; do ` +
	`printf "%s" "$f"; echo; ` +
	`case "$f" in /*) $q grep -n $g $m -e "$c" "$f" 2>/dev/null | cut -b 1-512; echo "=" ;; esac; done ;; esac`

// FileQuery is what a file search looks for.
type FileQuery struct {
	Dir             string `json:"dir"`
	Ignore          string `json:"ignore"` // folders left out, separated by ':'; "" none
	Name            string `json:"name"`   // "" any
	Recursive       bool   `json:"recursive"`
	FollowLinks     bool   `json:"followLinks"`
	Pattern         bool   `json:"pattern"` // Name is a shell pattern
	NameCase        bool   `json:"nameCase"`
	NameCharsets    bool   `json:"nameCharsets"` // also as code pages write Name
	SkipHidden      bool   `json:"skipHidden"`
	Content         string `json:"content"` // "" names only
	Words           bool   `json:"words"`
	Regex           bool   `json:"regex"`
	ContentCase     bool   `json:"contentCase"`
	ContentCharsets bool   `json:"contentCharsets"` // also as code pages write Content
	FirstHit        bool   `json:"firstHit"`
}

// FileHit is one row of a result.
type FileHit struct {
	Path string `json:"path"`
	Line int    `json:"line"` // 0: the file itself
	Text string `json:"text"` // the matching line, "" with Line 0
}

// FileSearchResult is what a file search found.
type FileSearchResult struct {
	Hits      []FileHit `json:"hits"`      // at most MaxFindResults, in the order found
	Truncated bool      `json:"truncated"` // there were more
	TimedOut  bool      `json:"timedOut"`  // FindTimeout passed; Hits is what was found until then
	Partial   bool      `json:"partial"`   // there were errors, usually files that may not be read
}

// lineWriter hands read one line at a time, until read wants no more. A line
// longer than a path is left out.
type lineWriter struct {
	read       func(line string) bool
	line       []byte
	long, done bool
}

func (w *lineWriter) Write(p []byte) (int, error) {
	n := len(p)
	for !w.done && len(p) > 0 {
		part, rest, eol := bytes.Cut(p, []byte("\n"))
		p = rest
		if w.long = w.long || len(w.line)+len(part) > MaxFindPath; !w.long {
			w.line = append(w.line, part...)
		}
		if !eol {
			break
		}
		if !w.long {
			w.done = !w.read(string(w.line))
		}
		w.line, w.long = w.line[:0], false
	}
	return n, nil
}

// findOutput reads what findScript prints and calls stop when there is one row
// too many.
type findOutput struct {
	content   bool   // a file is followed by its matching lines and "="
	word      string // searched in all encodings: it tells how to decode a line
	hits      []FileHit
	ran       bool   // findSign came: the search runs
	file      string // the file whose lines follow; "" between files
	found     bool   // one of its lines is a row
	end       int    // the status of find; -1 before its end
	failed    bool   // an error was printed
	truncated bool
	stop      context.CancelFunc
}

func (o *findOutput) read(line string) bool {
	switch {
	case !o.ran: // the start files of a login shell
		o.ran = line == findSign
	case o.file != "" && line == "=":
		if !o.found {
			o.add(FileHit{Path: o.file})
		}
		o.file = ""
	case o.file != "":
		number, text, ok := strings.Cut(line, ":")
		if at, err := strconv.Atoi(number); ok && err == nil && at > 0 {
			text = strings.Map(func(r rune) rune {
				if unicode.IsControl(r) {
					return ' '
				}
				return r
			}, strings.ToValidUTF8(legible(text, o.word), string(utf8.RuneError)))
			o.found = true
			o.add(FileHit{Path: o.file, Line: at, Text: strings.TrimSpace(text)})
		}
	case strings.HasPrefix(line, "/"):
		if o.content {
			o.file, o.found = line, false
		} else {
			o.add(FileHit{Path: line})
		}
	case strings.HasPrefix(line, "="):
		if status, err := strconv.Atoi(line[1:]); err == nil && status >= 0 {
			o.end = status
		}
	case line != "":
		o.failed = true
	}
	return !o.truncated
}

func (o *findOutput) add(hit FileHit) {
	if o.truncated = len(o.hits) == MaxFindResults; o.truncated {
		o.stop()
		return
	}
	o.hits = append(o.hits, hit)
}

// tail keeps the end of what is written to it.
type tail struct{ b []byte }

func (t *tail) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	t.b = t.b[max(0, len(t.b)-maxFindStderr):]
	return len(p), nil
}

func (t *tail) lastLine() string {
	s := strings.TrimSpace(string(t.b))
	return strings.TrimSpace(s[strings.LastIndexByte(s, '\n')+1:])
}

// globLiteral makes a shell pattern that matches s alone.
var globLiteral = strings.NewReplacer(`\`, `[\\]`, `*`, `[*]`, `?`, `[?]`, `[`, `[[]`)

// checkDir checks the start folder and drops the slashes at its end.
func checkDir(dir string) (string, error) {
	dir = strings.TrimSpace(dir)
	switch {
	case dir == "":
		return "", invalidField("dir", "must not be empty")
	case len(dir) > MaxFindPath:
		return "", invalidField("dir", "more than %d bytes", MaxFindPath)
	case strings.ContainsFunc(dir, unicode.IsControl):
		return "", invalidField("dir", "must not hold control characters")
	case dir != "~" && !strings.HasPrefix(dir, "~/") && !strings.HasPrefix(dir, "/"):
		return "", invalidField("dir", "must be a full path, ~ or start with ~/")
	}
	return cmp.Or(strings.TrimRight(dir, "/"), "/"), nil
}

// ignored makes the script's lines for the folders to leave out.
func ignored(list string) (names, paths []string, err error) {
	for _, entry := range strings.Split(list, ":") {
		entry = strings.TrimSpace(entry)
		full := strings.HasPrefix(entry, "/")
		if full {
			entry = cmp.Or(strings.TrimRight(entry, "/"), "/")
		}
		switch {
		case entry == "":
		case strings.ContainsFunc(entry, unicode.IsControl):
			return nil, nil, invalidField("ignore", "must not hold control characters")
		case full && len(entry) <= MaxFindPath:
			paths = append(paths, "p"+globLiteral.Replace(entry))
		case !strings.Contains(entry, "/") && len(entry) <= maxFindName:
			names = append(names, "i"+entry)
		default:
			return nil, nil, invalidField("ignore", `"%s" must be a folder name or a full path`, entry)
		}
	}
	if len(names)+len(paths) > MaxFindIgnore {
		return nil, nil, invalidField("ignore", "more than %d folders", MaxFindIgnore)
	}
	return names, paths, nil
}

func beyondASCII(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return r >= utf8.RuneSelf })
}

// encoded is the text of the fields that are also searched as code pages write
// it, "" for a field that is not: it takes a box and letters outside ASCII.
func (q FileQuery) encoded() (name, content string) {
	if n := strings.TrimSpace(q.Name); q.NameCharsets && beyondASCII(n) {
		name = n
	}
	if q.ContentCharsets && beyondASCII(q.Content) {
		content = q.Content
	}
	return name, content
}

// refuseEncoded refuses what a search in all encodings would not find: it
// compares bytes.
func (q FileQuery) refuseEncoded() error {
	name, content := q.encoded()
	switch {
	case name == "" && content == "":
	case name != "" && !q.NameCase:
		return invalidField("name", `"All encodings" compares letters outside ASCII exactly: switch "Match case" on`)
	case name != "" && q.Pattern && strings.ContainsAny(name, "?["):
		return invalidField("name", `"All encodings" works without ? and [ in a shell pattern`)
	case q.Content != "" && (q.Words || q.Regex):
		return invalidField("content", `"All encodings" works without "Whole words" and "Regular expression"`)
	case beyondASCII(q.Content) && !q.ContentCase:
		return invalidField("content", `"All encodings" compares letters outside ASCII exactly: switch "Match case" on`)
	}
	return nil
}

// input checks a query and makes the standard input of findScript.
func (q FileQuery) input() ([]byte, error) {
	dir, err := checkDir(q.Dir)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(q.Name)
	switch {
	case len(name) > maxFindName:
		return nil, invalidField("name", "more than %d bytes", maxFindName)
	case strings.ContainsFunc(name, unicode.IsControl):
		return nil, invalidField("name", "must not hold control characters")
	case strings.Contains(name, "/"):
		return nil, invalidField("name", "must not hold /")
	case q.Pattern && (len(name)-len(strings.TrimRight(name, `\`)))%2 == 1:
		return nil, invalidField("name", `must not end with \`)
	case len(q.Content) > MaxFindContent:
		return nil, invalidField("content", "more than %d bytes", MaxFindContent)
	case strings.ContainsFunc(q.Content, unicode.IsControl):
		return nil, invalidField("content", "must not hold control characters")
	}
	names, paths, err := ignored(q.Ignore)
	if err != nil {
		return nil, err
	}
	if err := q.refuseEncoded(); err != nil {
		return nil, err
	}
	nameAll, contentAll := q.encoded()

	named, content := name != "", q.Content != ""
	var flags strings.Builder
	for _, f := range []struct {
		letter byte
		set    bool
	}{
		{'R', q.Recursive},
		{'L', q.FollowLinks},
		{'h', q.SkipHidden},
		{'I', named && !q.NameCase},
		{'i', content && !q.ContentCase},
		{'w', content && q.Words},
		{'1', content && q.FirstHit},
		// only there do case, ? and [ or the expression depend on the locale
		{'b', nameAll != ""},
		{'u', nameAll == "" && (beyondASCII(name) && (!q.NameCase || q.Pattern && strings.ContainsAny(name, "?[")) ||
			beyondASCII(q.Content) && (!q.ContentCase || q.Words || q.Regex))},
		// plain text is compared byte by byte, unless its letters outside ASCII
		// are to be found in either case
		{'r', content && !q.Regex && !q.Words && (q.ContentCase || !beyondASCII(q.Content))},
	} {
		if f.set {
			flags.WriteByte(f.letter)
		}
	}

	expr := q.Content
	if !q.Regex {
		var b strings.Builder
		for _, r := range q.Content {
			if strings.ContainsRune(`.[\()*+?{|^$`, r) {
				b.WriteByte('\\')
			}
			b.WriteRune(r)
		}
		expr = b.String()
	}
	if contentAll != "" {
		expr = "(" + strings.Join(charsetVariants(expr), "|") + ")"
	}

	switch {
	case !named:
		name = "*"
	case !q.Pattern:
		name = "*" + globLiteral.Replace(name) + "*"
	case !strings.ContainsAny(name, "*?["):
		name = "*" + name + "*"
	}

	patterns := []string{name}
	if nameAll != "" {
		patterns = charsetVariants(name)
	}
	lines := append([]string{dir, flags.String(), expr, "Ж", "ж"}, names...)
	lines = append(lines, paths...)
	for _, p := range patterns {
		lines = append(lines, "n"+p)
	}
	return []byte(strings.Join(lines, "\n") + "\n"), nil
}

// failure is the error of a script that ended before the search ran.
func (q FileQuery) failure(status int, last string) error {
	switch {
	case status == 3 && last != "":
		return errf(CodeIO, "%s", last)
	case status == 4:
		return errf(CodeUnsupported, "the find of this machine cannot do this search: %s", last)
	case status == 5 && q.Regex:
		return invalidField("content", "%s", last)
	case status == 5:
		return errf(CodeUnsupported, "the grep of this machine cannot do this search: %s", last)
	case status == 6:
		return errf(CodeUnsupported, "this machine has no UTF-8 locale (or no grep): letters outside ASCII can be searched "+
			`only with "Match case" on and "Whole words" and "Regular expression" off`)
	case status == 127:
		return errf(CodeUnsupported, "the server has no sh or no find: file search needs a POSIX system")
	}
	return errf(CodeIO, "%s", cmp.Or(last, fmt.Sprintf("find failed with status %d", status)))
}

// FindFiles looks for files by name and content on the machine the session is
// on. It only reads. One search per session at a time.
func (s *Service) FindFiles(id uint64, q FileQuery) (FileSearchResult, error) {
	var none FileSearchResult
	input, err := q.input()
	if err != nil {
		return none, err
	}
	user, local, release, err := s.claimFind(id)
	if err != nil {
		return none, err
	}
	defer release()
	ctx, stop := context.WithTimeout(user, cmp.Or(s.findTimeout, FindTimeout))
	defer stop()

	_, word := q.encoded()
	out := &findOutput{content: q.Content != "", word: word, hits: []FileHit{}, end: -1, stop: stop}
	var errOut tail
	status, err := s.runScript(ctx, session.ID(id), local, findScript, input, &lineWriter{read: out.read}, &errOut)

	res := FileSearchResult{Hits: out.hits, Truncated: out.truncated}
	switch {
	case user.Err() != nil:
		return none, errf(CodeCanceled, "the search was stopped")
	case res.Truncated:
	case ctx.Err() != nil || out.end == 124: // 124: the server's timeout
		res.TimedOut = true
	case err != nil:
		return none, err
	case out.ran:
		res.Partial = out.failed || out.end < 0
	default:
		return none, q.failure(status, errOut.lastLine())
	}
	return res, nil
}

// claimFind takes the one place of a session for a search or a listing. user
// ends when the user ends it; release gives the place back.
func (s *Service) claimFind(id uint64) (user context.Context, local bool, release func(), err error) {
	info, err := s.info(session.ID(id))
	if err != nil {
		return nil, false, nil, err
	}
	if info.State != session.StateConnected.String() {
		return nil, false, nil, coreError(session.ErrNotConnected, CodeNotConnected)
	}
	if info.Kind == "tunnel" || info.Kind == "editor" {
		return nil, false, nil, coreError(session.ErrUnsupported, CodeUnsupported)
	}
	user, cancel := context.WithCancel(context.Background())
	if err := s.addFind(session.ID(id), cancel); err != nil {
		cancel()
		return nil, false, nil, err
	}
	return user, info.Kind == "local", func() {
		s.removeFind(session.ID(id))
		cancel()
	}, nil
}

// addFind records the running search of a session, so that it can be canceled.
func (s *Service) addFind(id session.ID, cancel context.CancelFunc) error {
	s.sessMu.Lock()
	defer s.sessMu.Unlock()
	switch m := s.meta[id]; {
	case m == nil:
		return errNoSession()
	case m.find != nil:
		return errf(CodeBusy, "a search is already running")
	default:
		m.find = cancel
		return nil
	}
}

func (s *Service) removeFind(id session.ID) {
	s.sessMu.Lock()
	defer s.sessMu.Unlock()
	if m := s.meta[id]; m != nil {
		m.find = nil
	}
}

// stopFind cancels the running search. Guarded by Service.sessMu.
func (m *meta) stopFind() {
	if m.find != nil {
		m.find()
	}
}

// CancelFindFiles stops the running search of a session; without one it does
// nothing.
func (s *Service) CancelFindFiles(id uint64) error {
	s.sessMu.Lock()
	defer s.sessMu.Unlock()
	if m := s.meta[session.ID(id)]; m != nil {
		m.stopFind()
	}
	return nil
}
