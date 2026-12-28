//go:build unix

package app_test

// "All encodings": text with letters outside ASCII is also searched as the
// single-byte code pages write it. The bytes below are those of the code pages
// themselves, so that the tests do not share a table with the code.

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

// "жук": UTF-8, then CP855, CP866, ISO 8859-5, KOI8 and Windows-1251.
var beetle = []string{"жук", "\xe9\xe7\xc6", "\xa6\xe3\xaa", "\xd6\xe3\xda", "\xd6\xd5\xcb", "\xe6\xf3\xea"}

const (
	refusedNameCase    = `name: "All encodings" compares letters outside ASCII exactly: switch "Match case" on`
	refusedContentCase = `content: "All encodings" compares letters outside ASCII exactly: switch "Match case" on`
	refusedExpression  = `content: "All encodings" works without "Whole words" and "Regular expression"`
	refusedWildcard    = `name: "All encodings" works without ? and [ in a shell pattern`
)

// around puts before and after around each of the values.
func around(before string, values []string, after string) []string {
	var out []string
	for _, v := range values {
		out = append(out, before+v+after)
	}
	return out
}

func alternatives(values []string) string { return "(" + strings.Join(values, "|") + ")" }

// encoded is a query for names and contents with "All encodings" on in both.
func encoded(name, content string) app.FileQuery {
	q := byName("~", name)
	q.Content, q.NameCharsets, q.ContentCharsets = content, true, true
	return q
}

// Red if a code page is missing, comes twice or out of order, or one that
// cannot write the whole text takes part.
func TestCharsetVariants(t *testing.T) {
	t.Parallel()
	for text, want := range map[string][]string{
		"жук":  beetle,
		"Ёж":   {"Ёж", "\x85\xe9", "\xf0\xa6", "\xa1\xd6", "\xb3\xd6", "\xdd\xe6", "\xa8\xe6"},
		"café": {"café", "caf\x82", "caf\xe9", "caf\x8e"},
		"αβ":   {"αβ", "\xe1\xe2"},
		"a.b":  {"a.b"},
		"ж漢":   {"ж漢"},
		// a single byte from 0x80 to 0xBF is inside almost any UTF-8 text
		"é":   {"é", "\xe9"},
		"ж":   {"ж", "\xe9", "\xd6", "\xe6"},
		"ї":   {"ї", "\xf5", "\xf7"},
		"*ї*": around("*", []string{"ї", "\x8c", "\xf5", "\xf7", "\xa7", "\xbb", "\xbf"}, "*"),
	} {
		if got := app.CharsetVariants(text); !slices.Equal(got, want) {
			t.Errorf("CharsetVariants(%q) = %q, want %q", text, got, want)
		}
	}
}

// Red if a search that would miss what it promises to find is run, or one that
// would not is refused.
func TestFindCharsetsRefused(t *testing.T) {
	t.Parallel()
	srv := newFindServer(t, answers(ran(""), "", 0))
	f := newFixture(t)
	id, _ := srv.sessionOn(f, "a")
	change := func(q app.FileQuery, f func(*app.FileQuery)) app.FileQuery { f(&q); return q }
	for _, c := range []struct {
		q       app.FileQuery
		message string
	}{
		{change(encoded("Жук", ""), func(q *app.FileQuery) { q.NameCase = false }), refusedNameCase},
		{change(encoded("", "Жук"), func(q *app.FileQuery) { q.ContentCase = false }), refusedContentCase},
		{change(encoded("", "жук"), func(q *app.FileQuery) { q.Words = true }), refusedExpression},
		{change(encoded("", "жук"), func(q *app.FileQuery) { q.Regex = true }), refusedExpression},
		// while names are compared byte by byte, so is everything else
		{change(encoded("жук", "bug"), func(q *app.FileQuery) { q.Words = true }), refusedExpression},
		{change(encoded("жук", "Жук"), func(q *app.FileQuery) { q.ContentCharsets, q.ContentCase = false, false }), refusedContentCase},
		// ? and [ stand for one byte there, and a letter of a UTF-8 name is two
		{encoded("ж?к*", ""), refusedWildcard},
		{encoded("ж[у]к", ""), refusedWildcard},
	} {
		wantFail(t, f, id, c.q, app.CodeInvalid, c.message)
	}
	if n := len(srv.commands()); n != 0 {
		t.Errorf("%d commands for refused searches", n)
	}
	for _, q := range []app.FileQuery{
		// a box counts only with letters outside ASCII in its field
		change(encoded("Bug", "Bug"), func(q *app.FileQuery) { q.NameCase, q.ContentCase, q.Words, q.Regex = false, false, true, true }),
		change(encoded("", ""), func(q *app.FileQuery) { q.NameCase, q.ContentCase, q.Words, q.Regex = false, false, true, true }),
		change(encoded("a?[b]", "жук"), func(*app.FileQuery) {}),
		// the contents alone leave the names as they are
		change(encoded("Жук?", "жук"), func(q *app.FileQuery) { q.NameCharsets, q.NameCase = false, false }),
		// plain text is no pattern
		change(encoded("ж?к[", ""), func(q *app.FileQuery) { q.Pattern = false }),
		change(encoded("жук*", "bug"), func(q *app.FileQuery) { q.ContentCase = false }),
	} {
		if _, err := f.svc.FindFiles(id, q); err != nil {
			t.Errorf("FindFiles(%+v): %v", q, err)
		}
	}
}

// Red if the flags, the expression or the name lines differ, or a value becomes
// part of the command.
func TestFindCharsetsSendsTheQuery(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var in string
	srv := newFindServer(t, func(_ context.Context, ch ssh.Channel, _ string) int {
		b, _ := io.ReadAll(ch)
		mu.Lock()
		in = string(b)
		mu.Unlock()
		io.WriteString(ch, ran(""))
		return 0
	})
	f := newFixture(t)
	id, _ := srv.sessionOn(f, "a")
	change := func(q app.FileQuery, f func(*app.FileQuery)) app.FileQuery { f(&q); return q }
	all := []string{"n*"}
	named := around("n*", beetle, "*")
	for _, c := range []struct {
		q           app.FileQuery
		flags, expr string
		names       []string
	}{
		{encoded("", "жук"), "Rr", alternatives(beetle), all},
		{encoded("", "жук.("), "Rr", alternatives(around("", beetle, `\.\(`)), all},
		{encoded("жук", ""), "Rb", "", named},
		{encoded("жук", "bug"), "Rbr", "bug", named},
		{encoded("жук", "жук"), "Rbr", alternatives(beetle), named},
		{change(encoded("жук", "жук"), func(q *app.FileQuery) { q.ContentCharsets, q.FirstHit = false, true }), "R1br", "жук", named},
		{change(encoded("жук?", ""), func(q *app.FileQuery) { q.Pattern = false }), "Rb", "", around("n*", beetle, "[?]*")},
		{change(encoded("жук*", ""), func(*app.FileQuery) {}), "Rb", "", around("n", beetle, "*")},
		{change(encoded("Жук", "жук"), func(q *app.FileQuery) { q.NameCharsets, q.NameCase = false, false }), "RIur", alternatives(beetle), []string{"n*Жук*"}},
		{encoded("bug", "bug"), "Rr", "bug", []string{"n*bug*"}},
		{encoded("", ""), "R", "", all},
	} {
		_, err := f.svc.FindFiles(id, c.q)
		check(t, err)
		mu.Lock()
		got := strings.Split(strings.TrimSuffix(in, "\n"), "\n")
		mu.Unlock()
		want := append([]string{"~", c.flags, c.expr, "Ж", "ж"}, c.names...)
		if !slices.Equal(got, want) {
			t.Errorf("FindFiles(%+v)\nsends %q\nwant  %q", c.q, got, want)
		}
	}
	for _, v := range hostileValues {
		must(f.svc.FindFiles(id, encoded("ж"+v, "ж"+v)))(t)
	}
	fixedCommand(t, srv.commands(), planted, "жук", beetle[5])
	// The names are read in the locale they are compared in: the ash of musl
	// does not match ?* against bytes that are not UTF-8 in any other, and
	// ends the script. No shell of this machine shows that.
	command := srv.commands()[0]
	set, read := strings.Index(command, "LC_ALL=C; export LC_ALL"), strings.Index(command, "while IFS= read -r x")
	if set < 0 || read < 0 || set > read {
		t.Errorf("the C locale is set at %d, the names are read at %d", set, read)
	}
}

// pages are the encodings of the test files, with "жук" in each.
var pages = map[string]string{"u8": beetle[0], "dos": beetle[2], "koi": beetle[4], "w1251": beetle[5]}

// encodedTree holds, per code page, a file named in it and a file that holds the
// text in it, and what must never be found by these searches.
func encodedTree(t *testing.T) (root string) {
	t.Helper()
	root = t.TempDir()
	for tag, v := range pages {
		write(t, root+"/name/"+v+"-"+tag, "")
		write(t, root+"/text/"+tag, "other\n"+v+" "+tag+"\n")
	}
	write(t, root+"/text/u16", "\xff\xfe6\x04C\x04:\x04\n\x00")
	write(t, root+"/both/"+beetle[5]+".log", beetle[4]+" koi\n")
	write(t, root+"/west/caf\xe9", "")
	write(t, root+"/west/café", "")
	// UTF-8 Russian holds the bytes that CP437 and Macintosh write "é" with
	write(t, root+"/accent/russian", "это просто текст, ничего особенного\n")
	write(t, root+"/accent/latin", "caf\xe9 ok\n")
	return root
}

// encodedSearches is what has to hold on a server and on this computer alike.
func encodedSearches(t *testing.T, f *fixture, id uint64, root string) {
	t.Helper()
	// run returns the paths below dir, with the lines found in them
	run := func(dir string, q app.FileQuery) []string {
		t.Helper()
		q.Dir = root + "/" + dir
		var got app.FileSearchResult
		var err error
		within(t, waitFor, "FindFiles", func() { got, err = f.svc.FindFiles(id, q) })
		if err != nil || got.Partial {
			t.Errorf("FindFiles(%+v): %+v, %v", q, got, err)
		}
		var out []string
		for _, h := range got.Hits {
			row := strings.TrimPrefix(h.Path, q.Dir+"/")
			if h.Line != 0 {
				row += fmt.Sprintf(":%d:%s", h.Line, h.Text)
			}
			out = append(out, row)
		}
		slices.Sort(out)
		return out
	}
	expect := func(label, dir string, q app.FileQuery, want ...string) {
		t.Helper()
		if got := run(dir, q); !slices.Equal(got, slices.Sorted(slices.Values(want))) {
			t.Errorf("%s: %q, want %q", label, got, want)
		}
	}
	var names, texts []string
	for tag, v := range pages {
		names = append(names, v+"-"+tag)
		texts = append(texts, tag+":2:жук "+tag)
	}
	plain := func(q app.FileQuery) app.FileQuery { q.NameCharsets, q.ContentCharsets = false, false; return q }

	expect("names", "name", encoded("жук", ""), names...)
	expect("names, UTF-8 only", "name", plain(encoded("жук", "")), beetle[0]+"-u8")
	// a pattern that begins with such a letter
	expect("names by pattern", "name", encoded("жук-*", ""), names...)
	expect("contents", "text", encoded("", "жук"), texts...)
	expect("contents, UTF-8 only", "text", plain(encoded("", "жук")), "u8:2:жук u8")
	first := encoded("", "жук")
	first.FirstHit = true
	expect("first match", "text", first, texts...)
	expect("both", "both", encoded("жук", "жук"), beetle[5]+".log:1:жук koi")
	expect("Western names", "west", encoded("café", ""), "caf\xe9", "café")
	expect("one accented letter", "accent", encoded("", "é"), "latin:1:café ok")
	// a line that is cut at 512 bytes, with its number, is decoded all the same;
	// one whose text is cut off keeps what it cannot show
	write(t, root+"/long/seen", beetle[5]+" "+strings.Repeat("\xe6", 600)+"\n")
	expect("a cut line", "long", encoded("", "жук"), "seen:1:жук "+strings.Repeat("ж", app.MaxFindText-6))
	write(t, root+"/past/unseen", "\xf1"+strings.Repeat(".", 600)+beetle[5]+"\n")
	expect("text past the cut", "past", encoded("", "жук"), "unseen:1:\uFFFD"+strings.Repeat(".", app.MaxFindText-3))
}

// Red if a file named or written in a code page is not found with the box, or
// is found without it.
func TestFindCharsetsOverSSH(t *testing.T) {
	t.Parallel()
	for _, shell := range []string{"", "dash", "busybox"} {
		t.Run("shell "+shell, func(t *testing.T) {
			t.Parallel()
			bin := toolbox(t, shell, true)
			root := encodedTree(t)
			srv := newFindServer(t, realShell(bin, root, root))
			f := newFixture(t)
			id, _ := srv.sessionOn(f, "a")
			encodedSearches(t, f, id, root)
		})
	}
}

// Red if the local search differs from that of a server.
func TestFindCharsetsLocal(t *testing.T) {
	root := encodedTree(t)
	f, id := local(t, root)
	encodedSearches(t, f, id, root)
}

// shown searches contents in all encodings on a server whose grep found line,
// and returns the path and the text of the row.
func shown(t *testing.T, q app.FileQuery, path, line string) (string, string) {
	t.Helper()
	srv := newFindServer(t, answers(ran(path+"\n7:"+line+"\n=\n"), "", 0))
	f := newFixture(t)
	id, _ := srv.sessionOn(f, "a")
	got := must(f.svc.FindFiles(id, q))(t)
	if len(got.Hits) != 1 || got.Hits[0].Line != 7 {
		t.Fatalf("%q: %+v", line, got)
	}
	return got.Hits[0].Path, got.Hits[0].Text
}

// Red if a line in a code page stays unreadable, a line that cannot be told is
// guessed at, control characters come through the decoding, or a path is
// decoded with its line.
func TestFindCharsetsShowsLines(t *testing.T) {
	t.Parallel()
	off := encoded("", "жук")
	off.ContentCharsets = false
	const old = "\xf1\xf2\xe0\xf0\xfb\xe9 " // "старый " in Windows-1251
	for label, c := range map[string]struct {
		q          app.FileQuery
		line, want string
	}{
		"Windows-1251": {encoded("", "жук"), old + "\xe6\xf3\xea", "старый жук"},
		"KOI8":         {encoded("", "жук"), "\xd3\xd4\xc1\xd2\xd9\xca \xd6\xd5\xcb", "старый жук"},
		"CP866":        {encoded("", "жук"), "\xe1\xe2\xa0\xe0\xeb\xa9 \xa6\xe3\xaa", "старый жук"},
		"ISO 8859-5":   {encoded("", "жук"), "\xd6\xe3\xda", "жук"},
		"Western":      {encoded("", "é"), "caf\xe9 ok", "café ok"},
		"controls":     {encoded("", "жук"), "\t\xd6\xe3\xda\x1b[31m\x01x\r", "жук [31m x"},
		// no variant of the text: nothing says which code page it is
		"no variant": {encoded("", "жук"), "a \xf1\xf2 b", "a \uFFFD b"},
		"box off":    {off, "жук " + beetle[5], "жук \uFFFD"},
		// UTF-8 is not a code page: what is readable stays
		"mixed":             {encoded("", "жук"), "жук \xf1", "жук \uFFFD"},
		"UTF-8 as it was":   {encoded("", "жук"), "ёж и жук", "ёж и жук"},
		"text not ASCII":    {encoded("", "жук"), old + "\xe6\xf3\xea!", "старый жук!"},
		"a plain ASCII one": {encoded("", "bug"), "\xf1 bug", "\uFFFD bug"},
	} {
		t.Run(label, func(t *testing.T) {
			t.Parallel()
			const path = "/d/\xe6\xf3\xea.txt"
			gotPath, text := shown(t, c.q, path, c.line)
			if text != c.want || gotPath != path {
				t.Errorf("line %q is %q in %q, want %q in %q", c.line, text, gotPath, c.want, path)
			}
		})
	}
}

// Red if a line in one of the common code pages reads, but wrongly: several
// write a lower-case Russian word in the same bytes and differ elsewhere.
// Macintosh Cyrillic is Windows-1251 but for capitals and "я", KOI8-R is KOI8-U
// but for Ukrainian letters; the wider spread one has to be taken.
func TestFindCharsetsTakesTheLikelyCodePage(t *testing.T) {
	t.Parallel()
	for label, c := range map[string]struct {
		content, line, want string
	}{
		"Windows-1251": {"жук", "\xd1\xf2\xe0\xf0\xfb\xe9 \xe6\xf3\xea \xe8 \xff", "Старый жук и я"},
		"KOI8-U":       {"жук", "\xc3\xc5\xca \xd6\xd5\xcb \xcd\xa6\xca", "цей жук мій"},
		"Windows-1252": {"é", "\x93caf\xe9\x94 \x805", "“café” €5"},
	} {
		t.Run(label, func(t *testing.T) {
			t.Parallel()
			if _, text := shown(t, encoded("", c.content), "/f", c.line); text != c.want {
				t.Errorf("line %q is %q, want %q", c.line, text, c.want)
			}
		})
	}
}
