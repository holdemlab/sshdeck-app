package app

import (
	"errors"
	"fmt"

	"github.com/holdemlab/sshdeck-core/localshell"
	"github.com/holdemlab/sshdeck-core/session"
)

// Code classifies an error for the page. It travels inside the message text,
// which all three Wails transports keep.
type Code string

const (
	CodeInvalid       Code = "E_INVALID"
	CodeNotFound      Code = "E_NOT_FOUND"
	CodeExists        Code = "E_EXISTS"
	CodeBusy          Code = "E_BUSY"
	CodeNotConnected  Code = "E_NOT_CONNECTED"
	CodeNoPrompt      Code = "E_NO_PROMPT"
	CodeUnsupported   Code = "E_UNSUPPORTED"
	CodeConfig        Code = "E_CONFIG"         // sessions.yaml or the import source cannot be read or is invalid
	CodeIO            Code = "E_IO"             // a file or network operation failed
	CodeCanceled      Code = "E_CANCELED"       // the user closed the file picker
	CodeConfirmPublic Code = "E_CONFIRM_PUBLIC" // a forward would listen on a non-loopback address; repeat with allowPublic
	CodeInternal      Code = "E_INTERNAL"
	CodeBackup        Code = "E_BACKUP"     // not a backup, unsupported version, or its content is invalid
	CodePassphrase    Code = "E_PASSPHRASE" // wrong passphrase, or the file is damaged
)

// Error is what every bound method returns on failure.
type Error struct {
	Code Code
	Msg  string
	Err  error // wrapped cause, may be nil
}

func (e *Error) Error() string { return "[" + string(e.Code) + "] " + e.Msg }

// Unwrap returns the cause.
func (e *Error) Unwrap() error { return e.Err }

// CodeOf returns the code of the first *Error in err's chain.
func CodeOf(err error) Code {
	if err == nil {
		return ""
	}
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return CodeInternal
}

func errf(code Code, format string, a ...any) error {
	return &Error{Code: code, Msg: fmt.Sprintf(format, a...)}
}

// wrap gives err a code and keeps its text as the message.
func wrap(code Code, err error) error {
	return &Error{Code: code, Msg: err.Error(), Err: err}
}

// invalidField is a validation error: "<jsonField>: <text>".
func invalidField(field, format string, a ...any) error {
	return errf(CodeInvalid, field+": "+format, a...)
}

var coreCodes = []struct {
	err  error
	code Code
}{
	{session.ErrNotFound, CodeNotFound},
	{session.ErrNoForward, CodeNotFound},
	{session.ErrInvalidSpec, CodeInvalid},
	{session.ErrBusy, CodeBusy},
	{session.ErrNotConnected, CodeNotConnected},
	{session.ErrNoPrompt, CodeNoPrompt},
	{session.ErrUnsupported, CodeUnsupported},
	{localshell.ErrUnsupported, CodeUnsupported},
	{session.ErrForwardExists, CodeExists},
	{session.ErrShutdown, CodeInternal},
}

// coreError maps an error of the core; other is the code of an error that is
// not one of its sentinels.
func coreError(err error, other Code) error {
	if err == nil {
		return nil
	}
	for _, c := range coreCodes {
		if errors.Is(err, c.err) {
			return wrap(c.code, err)
		}
	}
	return wrap(other, err)
}
