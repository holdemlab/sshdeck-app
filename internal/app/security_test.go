package app_test

import (
	"bytes"
	"testing"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

func noSecretOnDisk(t *testing.T, dir string, secrets ...string) {
	t.Helper()
	for _, name := range files(t, dir) {
		data := read(t, dir+"/"+name)
		for _, s := range secrets {
			if bytes.Contains(data, []byte(s)) {
				t.Errorf("%s contains a password or passphrase", name)
			}
		}
	}
}

func (f *fixture) login(id string) (prompted bool) {
	f.t.Helper()
	info := f.connect(id)
	res := f.attach(info.ID, 0)
	_, prompts := f.drive(info.ID, res.Att, "connected", stdAnswer)
	check(f.t, f.svc.CloseSession(info.ID))
	for _, p := range prompts {
		prompted = prompted || p.Kind == "secret"
	}
	return prompted
}

func TestPasswordsStayInMemory(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.add("a", newServer(t, nil))
	if !f.login(id) {
		t.Fatal("the first login asked no password")
	}
	if f.login(id) {
		t.Error("a remembered password was asked again")
	}
	check(t, f.svc.ForgetSecrets())
	if !f.login(id) {
		t.Error("ForgetSecrets did not forget")
	}
	must(f.svc.GenerateKey("k", "passphrase-xyz-42"))(t)

	s := app.DefaultSettings("linux")
	s.RememberPasswords = false
	must(f.svc.SaveSettings(s, "en"))(t)
	if !f.login(id) {
		t.Error("remember off: the password was not asked")
	}
	noSecretOnDisk(t, f.dir, password, "passphrase-xyz-42")
}

// Turning "remember passwords" off forgets them: turning it on again must not
// bring the old ones back.
func TestSwitchingRememberOffForgetsPasswords(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.add("a", newServer(t, nil))
	f.login(id)
	if f.login(id) {
		t.Fatal("the password was not remembered")
	}
	s := app.DefaultSettings("linux")
	s.RememberPasswords = false
	must(f.svc.SaveSettings(s, "en"))(t)
	s.RememberPasswords = true
	must(f.svc.SaveSettings(s, "en"))(t)
	if !f.login(id) {
		t.Error("a password remembered before the option was off is still used")
	}
}
