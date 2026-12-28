package app

import (
	"context"
	"errors"
	"path"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/holdemlab/sshdeck-core/session"
)

const (
	MaxFolders  = 1000
	ListTimeout = 10 * time.Second
)

// listScript prints the folders inside the folder on standard input: findSign,
// the folder as the machine writes it, a name per line and an empty line.
//
// Status 3 is a folder that cannot be entered or read, 4 a find that failed and
// 124 the time limit, which busybox reports as 143. timeout stands before the
// first look and before the one find that reads the folder, never before each
// name. Names with a line break are left out, and so is what is not a folder by
// its printed name, the links to files among them.
const listScript = `IFS= read -r d || exit 2; case "$d" in "~") d=$HOME ;; "~/"*) d=$HOME/${d#??} ;; esac; ` +
	`cd "$d" || exit 3; ` +
	`t=; for k in "timeout --foreground 15" "timeout 15"; do $k sh -c : >/dev/null 2>&1; ` +
	`case $? in 0 | 124) t=$k; break ;; esac; done; ` +
	`$t ls "$d/." >/dev/null || exit 3; ` +
	`NL=$(echo; echo .); NL=${NL%.}; echo; echo ` + findSign + `; pwd; ` +
	`{ $t find . -mindepth 1 -maxdepth 1 -name "*$NL*" -o -type d -print -o -type l -print; ` +
	`echo "=$?"; } | while IFS= read -r f; do case "$f" in ` +
	`./?*) if [ -d "$f" ]; then printf "%s" "${f#./}"; echo; fi ;; ` +
	`=0 | =1) echo ;; =124 | =143) exit 124 ;; =*) exit 4 ;; esac; done`

const listFailed = "the folder could not be listed"

// FolderList is the folders inside one folder of a session's machine.
type FolderList struct {
	Dir       string   `json:"dir"`     // full path as that machine writes it
	Parent    string   `json:"parent"`  // "" for /
	Folders   []string `json:"folders"` // names, hidden ones included, sorted; never nil
	Truncated bool     `json:"truncated"`
}

// listOutput reads what listScript prints.
type listOutput struct {
	list      FolderList
	ran, done bool // findSign came; the empty line at the end came
	stop      context.CancelFunc
}

// usableName tells whether a name can be shown and handed back as it is: the
// page and checkDir would change the others, or refuse them.
func usableName(name string) bool {
	return utf8.ValidString(name) && !strings.ContainsFunc(name, unicode.IsControl) &&
		strings.TrimRightFunc(name, unicode.IsSpace) == name
}

func (o *listOutput) read(line string) bool {
	switch {
	case !o.ran:
		o.ran = line == findSign
	case o.list.Dir == "":
		o.list.Dir = line
		return strings.HasPrefix(line, "/") && usableName(line)
	case line == "":
		o.done = true
	case !usableName(line) || line == "." || line == ".." || strings.Contains(line, "/"):
	case len(o.list.Folders) == MaxFolders:
		o.list.Truncated = true
		o.stop()
	default:
		o.list.Folders = append(o.list.Folders, line)
	}
	return !o.done && !o.list.Truncated
}

// ListFolders lists the folders inside dir on the machine the session is on. It
// only reads. It takes the place of a search: CancelFindFiles stops it.
func (s *Service) ListFolders(id uint64, dir string) (FolderList, error) {
	var none FolderList
	dir, err := checkDir(dir)
	if err != nil {
		return none, err
	}
	user, local, release, err := s.claimFind(id)
	if err != nil {
		return none, err
	}
	defer release()
	ctx, stop := context.WithTimeout(user, ListTimeout)
	defer stop()

	out := &listOutput{list: FolderList{Folders: []string{}}, stop: stop}
	var errOut tail
	status, err := s.runScript(ctx, session.ID(id), local, listScript, []byte(dir+"\n"), &lineWriter{read: out.read}, &errOut)

	list := out.list
	slow := errf(CodeIO, "listing the folder took more than 10 seconds")
	switch {
	case user.Err() != nil:
		return none, errf(CodeCanceled, "the listing was stopped")
	case out.done || list.Truncated:
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return none, slow
	case err != nil:
		return none, err
	case status == 124:
		return none, slow
	case status == 3 && errOut.lastLine() != "":
		return none, errf(CodeIO, "%s", errOut.lastLine())
	default:
		return none, errf(CodeIO, listFailed)
	}
	if list.Dir != "/" {
		list.Parent = path.Dir(list.Dir)
	}
	slices.Sort(list.Folders)
	list.Folders = slices.Compact(list.Folders)
	return list, nil
}
