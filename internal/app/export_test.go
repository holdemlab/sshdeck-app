package app

import "time"

// The public API picks a free name before it writes a key, so the refusal to
// overwrite can only be reached from here.
var CreateFile = createFile

var ParseFonts = parseFonts

// LogName builds the file name of a saved log. A session name with a slash or
// an empty one cannot be saved through the public API.
var LogName = logName

// SetFindTimeout shortens FindTimeout for one service, before its first search.
func SetFindTimeout(s *Service, d time.Duration) { s.findTimeout = d }

// CharsetVariants is what a search for text in all encodings looks for. Its
// byte values cannot be told apart through a result.
var CharsetVariants = charsetVariants

// EditorArgv builds the words of the command that opens a file in an editor.
var EditorArgv = editorArgv
