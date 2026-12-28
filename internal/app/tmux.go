package app

import (
	"bytes"
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/holdemlab/sshdeck-core/session"
)

const (
	tmuxTimeout = 10 * time.Second
	maxHistory  = 16 << 20 // bytes; the end of a longer history is kept
)

// tmuxScript prints the history of the tmux pane in front of one tab: findSign,
// then the text. Standard input holds the process of a local shell, or an empty
// line on a server, where the top process is the sshd or dropbear that serves
// this connection. The pane is that of the first client, on any socket of the
// user, that descends from the top process and is not suspended. The sockets are
// named with -L, for which tmux refuses a folder that is not the user's alone;
// -S would trust the server of whoever made it. With a full-screen program in the
// pane the screen that was there before it is kept apart by tmux, and comes
// between the history and the screen. tmux is only read. Only numbers are
// taken from ps and tmux into eval. Status 4 is nothing found.
const tmuxScript = `IFS= read -r t || exit 2; command -v tmux >/dev/null 2>&1 || exit 4; ` +
	`ps -A -o pid= -o ppid= -o comm= | { D="$"; while read -r p q c; do ` +
	`[ "$p" -gt 0 ] 2>/dev/null && [ "$q" -ge 0 ] 2>/dev/null || continue; eval "q$p=$q"; ` +
	`case "$c" in sshd*|*/sshd*|dropbear*) eval "h$p=1" ;; esac; done; ` +
	`if [ -z "$t" ]; then p=$$; while [ "${p:-0}" -gt 1 ]; do eval "h=${D}{h$p}"; ` +
	`if [ -n "$h" ]; then t=$p; break; fi; eval "p=${D}{q$p}"; done; fi; ` +
	`[ "$t" -gt 1 ] 2>/dev/null || exit 4; ` +
	`for s in "${TMUX_TMPDIR:-/tmp}/tmux-$(id -u)"/*; do [ -S "$s" ] || continue; ` +
	`tmux -L "${s##*/}" list-clients -F "#{client_pid} #{pane_id} #{alternate_on} #{history_size} #{client_flags}" 2>/dev/null | ` +
	`{ while read -r p n a h f; do case "$f" in *suspended*) continue ;; esac; case "$n" in %*) ;; *) continue ;; esac; [ "${n#?}" -ge 0 ] 2>/dev/null || continue; ` +
	`while [ "${p:-0}" -gt 1 ]; do if [ "$p" = "$t" ]; then echo; echo ` + findSign + `; ` +
	`if [ "$a" = 1 ]; then ` +
	`if [ "$h" -gt 0 ] 2>/dev/null; then tmux -u -L "${s##*/}" capture-pane -p -J -S - -E -1 -t "$n"; fi; ` +
	`v=$(tmux -u -L "${s##*/}" capture-pane -a -p -J -t "$n" 2>/dev/null) && { printf "%s" "$v"; echo; echo; }; ` +
	`tmux -u -L "${s##*/}" capture-pane -p -J -t "$n"; ` +
	`else tmux -u -L "${s##*/}" capture-pane -p -J -S - -t "$n"; fi; exit 10; fi; ` +
	`eval "p=${D}{q$p}"; done; done; }; [ $? = 10 ] && exit 0; done; exit 4; }`

// historyOutput keeps the end of what tmuxScript prints after findSign.
type historyOutput struct {
	b   []byte
	ran bool
}

func (o *historyOutput) Write(p []byte) (int, error) {
	const sign = "\n" + findSign + "\n"
	o.b = append(o.b, p...)
	if !o.ran {
		var after []byte
		if _, after, o.ran = bytes.Cut(o.b, []byte(sign)); o.ran {
			o.b = after
		} else {
			o.b = o.b[max(0, len(o.b)-len(sign)):]
		}
	} else if len(o.b) > 2*maxHistory {
		o.b = o.b[:copy(o.b, o.b[len(o.b)-maxHistory-1:])]
	}
	return len(p), nil
}

func (o *historyOutput) text() string {
	if !o.ran {
		return ""
	}
	b := o.b
	if len(b) > maxHistory { // from the start of a line
		_, b, _ = bytes.Cut(b[len(b)-maxHistory-1:], []byte("\n"))
	}
	lines := strings.Split(strings.ToValidUTF8(string(b), "\uFFFD"), "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " ")
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

// TmuxHistory returns the history, with the visible part, of the tmux pane in
// front of the tab, or "" when the tab shows no tmux that can be found. It only
// reads.
func (s *Service) TmuxHistory(id uint64) (string, error) {
	info, err := s.mgr.Info(session.ID(id))
	switch {
	case err != nil:
		return "", coreError(err, CodeNotFound)
	case info.State != session.StateConnected:
		return "", coreError(session.ErrNotConnected, CodeNotConnected)
	case info.Kind == session.KindTunnelOnly:
		return "", coreError(session.ErrUnsupported, CodeUnsupported)
	}
	local, pid := info.Kind == session.KindLocal, ""
	if local {
		pid = strconv.Itoa(info.PID)
	}
	ctx, stop := context.WithTimeout(context.Background(), tmuxTimeout)
	defer stop()
	var out historyOutput
	var errOut tail
	_, err = s.runScript(ctx, info.ID, local, tmuxScript, []byte(pid+"\n"), &out, &errOut)
	if err == nil && ctx.Err() != nil {
		err = errf(CodeIO, "reading the history of tmux took more than 10 seconds")
	}
	if err != nil {
		return "", err
	}
	return out.text(), nil
}
