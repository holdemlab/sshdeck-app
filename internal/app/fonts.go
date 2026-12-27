package app

// The fonts offered for the terminal: what fontconfig says is installed.

import (
	"cmp"
	"context"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	maxFonts      = 500
	maxFontOutput = 1 << 20 // of fc-list, bytes
	fontTimeout   = 3 * time.Second
	dualSpacing   = 90 // fontconfig: dual, mono and charcell are 90 or more
)

// Fonts lists the font families to choose from; empty where there is no list.
func (s *Service) Fonts() ([]string, error) {
	out := []string{}
	if s.opts.Fonts == nil {
		return out, nil
	}
	names, err := s.opts.Fonts()
	if err != nil {
		return nil, wrap(CodeIO, err)
	}
	for _, name := range names {
		if validFontFamily(name) {
			out = append(out, name)
		}
	}
	slices.SortFunc(out, func(a, b string) int {
		return cmp.Or(strings.Compare(strings.ToLower(a), strings.ToLower(b)), strings.Compare(a, b))
	})
	out = slices.Compact(out)
	return out[:min(len(out), maxFonts)], nil
}

// cappedOutput keeps the first max bytes and calls full when there are more.
type cappedOutput struct {
	data []byte
	max  int
	over bool
	full func()
}

func (c *cappedOutput) Write(p []byte) (int, error) {
	n := len(p)
	if room := c.max - len(c.data); n > room {
		p, c.over = p[:room], true
		c.full()
	}
	c.data = append(c.data, p...)
	return n, nil
}

// InstalledFonts asks fc-list for the monospace families that cover English.
// Without fc-list there is no list and no error.
func InstalledFonts() ([]string, error) {
	path, err := exec.LookPath("fc-list")
	if err != nil {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), fontTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, ":lang=en", "--format", "%{spacing}\t%{family}\n")
	out := &cappedOutput{max: maxFontOutput, full: cancel} // enough: stop it
	cmd.Stdout = out
	cmd.WaitDelay = time.Second // a child of it may hold the pipe open
	err = cmd.Run()
	if out.over {
		// What was read is used, without the line that was cut.
		return parseFonts(out.data[:strings.LastIndexByte(string(out.data), '\n')+1]), nil
	}
	if err != nil {
		return nil, err
	}
	return parseFonts(out.data), nil
}

// parseFonts reads "<spacing>\t<families>" lines and returns the first family
// name of the wide-spaced ones, in the order read.
func parseFonts(out []byte) []string {
	var names []string
	for line := range strings.SplitSeq(string(out), "\n") {
		spacing, families, ok := strings.Cut(line, "\t")
		if n, err := strconv.Atoi(spacing); !ok || err != nil || n < dualSpacing {
			continue
		}
		family, _, _ := strings.Cut(families, ",")
		if family = strings.TrimSpace(family); family != "" {
			names = append(names, family)
		}
	}
	return names
}
