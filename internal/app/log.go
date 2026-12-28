package app

import (
	"regexp"
	"time"

	"github.com/holdemlab/sshdeck-core/session"
)

// MaxLogBytes is the longest text SaveLog takes.
const MaxLogBytes = 32 << 20

var notInFileName = regexp.MustCompile(`[^A-Za-z0-9._-]`)

// logName is the file name offered for the log of a session.
func logName(session string, at time.Time) string {
	name := notInFileName.ReplaceAllString(session, "_")
	name = name[:min(len(name), 64)] // one byte each
	if name == "" {
		name = "session"
	}
	return "sshdeck-" + name + "-" + at.Format("20060102-150405") + ".log"
}

// SaveLog writes text to a file the user chooses and returns the name offered.
func (s *Service) SaveLog(id uint64, text string) (string, error) {
	info, err := s.info(session.ID(id))
	if err != nil {
		return "", err
	}
	if s.opts.SaveFile == nil {
		return "", errf(CodeUnsupported, "a file cannot be saved here")
	}
	if len(text) > MaxLogBytes {
		return "", invalidField("text", "more than %d bytes", MaxLogBytes)
	}
	name := logName(info.Name, time.Now())
	saved, err := s.opts.SaveFile(name, []byte(text))
	if err != nil {
		return "", wrap(CodeIO, err)
	}
	if !saved {
		return "", errf(CodeCanceled, "not saved")
	}
	return name, nil
}
