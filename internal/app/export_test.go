package app

// The public API picks a free name before it writes a key, so the refusal to
// overwrite can only be reached from here.
var CreateFile = createFile

var ParseFonts = parseFonts
