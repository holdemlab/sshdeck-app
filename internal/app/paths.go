package app

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// DataDir is where the app keeps its files: $SSHDECK_APP_DIR, else
// <user config dir>/sshdeck-app. It creates nothing.
func DataDir() (string, error) {
	if dir := os.Getenv("SSHDECK_APP_DIR"); dir != "" {
		if !filepath.IsAbs(dir) {
			return "", errors.New("SSHDECK_APP_DIR must be an absolute path")
		}
		return filepath.Clean(dir), nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(base) {
		return "", errors.New("the user config directory is not an absolute path")
	}
	return filepath.Join(base, "sshdeck-app"), nil
}

func (s *Service) sessionsPath() string   { return filepath.Join(s.dir, "sessions.yaml") }
func (s *Service) settingsPath() string   { return filepath.Join(s.dir, "settings.yaml") }
func (s *Service) statePath() string      { return filepath.Join(s.dir, "state.yaml") }
func (s *Service) knownHostsPath() string { return filepath.Join(s.dir, "known_hosts") }
func (s *Service) keysDir() string        { return filepath.Join(s.dir, "keys") }
func (s *Service) keyBookPath() string    { return filepath.Join(s.dir, "keys.yaml") }

// writeFile replaces path atomically.
func writeFile(path string, data []byte, mode fs.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // a no-op after the rename
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Chmod(mode)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
