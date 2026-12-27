package app_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"slices"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

func publicKey(t *testing.T) (line, fingerprint string) {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	check(t, err)
	k, err := ssh.NewPublicKey(pub)
	check(t, err)
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k))), ssh.FingerprintSHA256(k)
}

func TestKnownHosts(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	if got := must(f.svc.KnownHosts())(t); got == nil || len(got) != 0 {
		t.Errorf("missing file = %#v", got)
	}
	_, err := f.svc.ForgetHost("a")
	wantCode(t, err, app.CodeNotFound)

	k1, f1 := publicKey(t)
	k2, f2 := publicKey(t)
	lines := []string{
		"# a comment", "", "alpha.example " + k1, "[beta.example]:2222 " + k2, "@cert-authority alpha.example " + k2,
		"broken.example ssh-ed25519 notbase64!!", "alpha.example " + k2, "alpha.example.org " + k1,
	}
	write(t, f.path("known_hosts"), strings.Join(lines, "\n")+"\n")
	got := must(f.svc.KnownHosts())(t)
	want := []app.KnownHost{
		{Host: "alpha.example", Type: "ssh-ed25519", Fingerprint: f1},
		{Host: "[beta.example]:2222", Type: "ssh-ed25519", Fingerprint: f2},
		{Host: "alpha.example", Type: "ssh-ed25519", Fingerprint: f2},
		{Host: "alpha.example.org", Type: "ssh-ed25519", Fingerprint: f1},
	}
	if !slices.Equal(got, want) {
		t.Errorf("KnownHosts = %+v", got)
	}
	_, err = f.svc.ForgetHost("alpha")
	wantCode(t, err, app.CodeNotFound)
	left := must(f.svc.ForgetHost("alpha.example"))(t)
	if !slices.Equal(left, []app.KnownHost{want[1], want[3]}) {
		t.Errorf("left = %+v", left)
	}
	kept := []string{lines[0], lines[1], lines[3], lines[4], lines[5], lines[7]}
	if raw := string(read(t, f.path("known_hosts"))); raw != strings.Join(kept, "\n")+"\n" {
		t.Errorf("file after ForgetHost:\n%q", raw)
	}
	wantMode(t, f.path("known_hosts"), 0o600)
}

func TestForgottenHostIsAskedAgain(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.add("a", newServer(t, nil))
	info, _ := f.open(id)
	check(t, f.svc.CloseSession(info.ID))
	hosts := must(f.svc.KnownHosts())(t)
	if len(hosts) != 1 {
		t.Fatalf("hosts = %+v", hosts)
	}
	must(f.svc.ForgetHost(hosts[0].Host))(t)
	info = f.connect(id)
	res := f.attach(info.ID, 0)
	_, prompts := f.drive(info.ID, res.Att, "connected", stdAnswer)
	if len(prompts) == 0 || prompts[0].Kind != "hostkey" {
		t.Errorf("prompts = %+v", prompts)
	}
}

func TestChangedHostKeyIsRefusedWithoutAPrompt(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	srv := newServer(t, nil)
	_, port := hostPort(t, srv.Addr)
	other, _ := publicKey(t)
	write(t, f.path("known_hosts"), "[127.0.0.1]:"+itoa(port)+" "+other+"\n")
	info := f.connect(f.add("a", srv))
	res := f.attach(info.ID, 0)
	closed, _ := f.drive(info.ID, res.Att, "closed", nil)
	if !strings.Contains(closed.Reason, "SHA256:") {
		t.Errorf("reason = %q", closed.Reason)
	}
}
