package app

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"strings"

	"golang.org/x/crypto/ssh"
)

// KnownHost is one trusted host key.
type KnownHost struct {
	Host        string `json:"host"` // first field of the line, as written
	Type        string `json:"type"`
	Fingerprint string `json:"fingerprint"`
}

// parseKnownHost reads one line; markers, comments and broken lines are not
// hosts.
func parseKnownHost(line string) (KnownHost, bool) {
	f := strings.Fields(line)
	if len(f) < 3 || strings.HasPrefix(f[0], "#") || strings.HasPrefix(f[0], "@") {
		return KnownHost{}, false
	}
	key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(f[1] + " " + f[2]))
	if err != nil {
		return KnownHost{}, false
	}
	return KnownHost{Host: f[0], Type: key.Type(), Fingerprint: ssh.FingerprintSHA256(key)}, true
}

func (s *Service) readKnownHosts() ([]byte, error) {
	data, err := os.ReadFile(s.knownHostsPath())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, wrap(CodeIO, err)
	}
	return data, nil
}

func hostList(data []byte) []KnownHost {
	out := []KnownHost{}
	for _, line := range strings.Split(string(data), "\n") {
		if h, ok := parseKnownHost(line); ok {
			out = append(out, h)
		}
	}
	return out
}

// KnownHosts lists the trusted host keys in file order.
func (s *Service) KnownHosts() ([]KnownHost, error) {
	data, err := s.readKnownHosts()
	if err != nil {
		return nil, err
	}
	return hostList(data), nil
}

// ForgetHost removes the lines of one host and keeps every other byte.
func (s *Service) ForgetHost(host string) ([]KnownHost, error) {
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	data, err := s.readKnownHosts()
	if err != nil {
		return nil, err
	}
	var kept bytes.Buffer
	found := false
	for _, line := range strings.SplitAfter(string(data), "\n") {
		if h, ok := parseKnownHost(line); ok && h.Host == host {
			found = true
			continue
		}
		kept.WriteString(line)
	}
	if !found {
		return nil, errf(CodeNotFound, "no known host %q", host)
	}
	if err := writeFile(s.knownHostsPath(), kept.Bytes(), 0o600); err != nil {
		return nil, wrap(CodeIO, err)
	}
	return hostList(kept.Bytes()), nil
}
