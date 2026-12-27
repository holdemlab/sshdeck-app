package app_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

func TestErrorFormatAndUnwrap(t *testing.T) {
	t.Parallel()
	cause := errors.New("disk on fire")
	e := &app.Error{Code: app.CodeIO, Msg: "cannot write", Err: cause}
	if got := e.Error(); got != "[E_IO] cannot write" {
		t.Errorf("Error() = %q", got)
	}
	if !errors.Is(e, cause) {
		t.Error("Unwrap does not reach the cause")
	}
}

func TestCodeOf(t *testing.T) {
	t.Parallel()
	inner := &app.Error{Code: app.CodeBusy, Msg: "x"}
	for name, c := range map[string]struct {
		err  error
		want app.Code
	}{
		"nil":     {nil, ""},
		"direct":  {inner, app.CodeBusy},
		"wrapped": {fmt.Errorf("a: %w", inner), app.CodeBusy},
		"first":   {&app.Error{Code: app.CodeConfig, Err: inner}, app.CodeConfig},
		"foreign": {errors.New("x"), app.CodeInternal},
	} {
		if got := app.CodeOf(c.err); got != c.want {
			t.Errorf("%s: CodeOf = %q, want %q", name, got, c.want)
		}
	}
}

func TestConstants(t *testing.T) {
	t.Parallel()
	codes := []app.Code{app.CodeInvalid, app.CodeNotFound, app.CodeExists, app.CodeBusy, app.CodeNotConnected,
		app.CodeNoPrompt, app.CodeUnsupported, app.CodeConfig, app.CodeIO, app.CodeCanceled, app.CodeConfirmPublic, app.CodeInternal,
		app.CodeBackup, app.CodePassphrase}
	want := "E_INVALID E_NOT_FOUND E_EXISTS E_BUSY E_NOT_CONNECTED E_NO_PROMPT E_UNSUPPORTED E_CONFIG E_IO E_CANCELED E_CONFIRM_PUBLIC E_INTERNAL E_BACKUP E_PASSPHRASE "
	got := ""
	for _, c := range codes {
		got += string(c) + " "
	}
	if got != want {
		t.Errorf("codes = %s", got)
	}
	if app.EventName != "sshdeck:session" || app.Version != "0.1.0" {
		t.Error("EventName or Version differ from the contract")
	}
	if app.ReplayBytes != 1<<20 || app.MaxChunk != 4096 || app.HighWater != 512<<10 ||
		app.MaxWrite != 1<<20 || app.MaxKeyFile != 64<<10 || app.KeepAliveMinGap.Seconds() != 1 ||
		app.MaxBackupFile != 8<<20 || app.MinBackupPass != 12 {
		t.Error("a size or time constant differs from the contract")
	}
}
